// SPDX-License-Identifier: MIT

// Package sqlite is the SQLite dialect of schemycro. It works through database/sql with any
// SQLite driver.
//
// SQLite keeps no canonical catalog of CHECK constraints, collations, or defaults, only the
// text of each CREATE statement, which ALTER TABLE ... ADD COLUMN edits in place. Inspect
// therefore parses that text, normalized (case, spacing, comments, quoting), into the model,
// and cross-checks it with the pragmas table_xinfo, index_list, index_xinfo, and
// foreign_key_list.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/internal/seal"
)

// Dialect is the SQLite dialect.
type Dialect struct{}

var _ schemycro.Dialect = (*Dialect)(nil)

// Sealed implements schemycro.Dialect. It does nothing.
func (d *Dialect) Sealed(seal.Token) {}

// New returns the SQLite dialect.
func New() *Dialect { return &Dialect{} }

// Desired implements schemycro.Dialect. dev must be an empty database, such as a new in-memory
// one; as an in-memory database belongs to one connection, dev must be the connection that
// opened it. The tables, views and triggers ddl creates remain in dev. As SQLite compiles a
// column's DEFAULT only when a row omits the column, a view only when it is read, and a trigger
// only when a statement fires it, Desired prepares, without running, a SELECT from each view, a
// statement that fires each trigger, and an INSERT of default values into each table, and fails if
// one does not compile, such as a default calling a function dev lacks or a view or trigger
// reading a table that does not exist.
func (d *Dialect) Desired(ctx context.Context, dev *sql.Conn, ddl string) (*schemycro.Schema, error) {
	var n int
	if err := dev.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, errors.New("schemycro: the database for the desired schema is not empty")
	}
	if _, err := dev.ExecContext(ctx, ddl); err != nil {
		return nil, fmt.Errorf("desired schema: %w", err)
	}
	s, err := d.Inspect(ctx, dev)
	if err != nil {
		return nil, err
	}
	// The views first, as the triggers of a view read it, then the triggers, as an INSERT of
	// default values fires those of its table.
	for _, v := range s.Views {
		stmt, err := dev.PrepareContext(ctx, selectAll(v.Name))
		if err != nil {
			return nil, fmt.Errorf("desired schema: view %s: %w", v.Name, err)
		}
		if err := stmt.Close(); err != nil {
			return nil, err
		}
	}
	if err := compileTriggers(ctx, dev, s); err != nil {
		return nil, fmt.Errorf("desired schema: %w", err)
	}
	for _, t := range s.Tables {
		stmt, err := dev.PrepareContext(ctx, insertDefaults(t.Name))
		if err != nil {
			return nil, fmt.Errorf("desired schema: the defaults of %s: %w", t.Name, err)
		}
		if err := stmt.Close(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Diff implements schemycro.Dialect.
func (d *Dialect) Diff(current, desired *schemycro.Schema) []schemycro.Change {
	return diff.Changes(current, desired)
}

// Inspect implements schemycro.Dialect. It reads the main database of conn.
func (d *Dialect) Inspect(ctx context.Context, conn *sql.Conn) (*schemycro.Schema, error) {
	rows, err := conn.QueryContext(ctx, `
SELECT type, name, tbl_name, COALESCE(sql, '') FROM main.sqlite_schema
WHERE name NOT LIKE 'sqlite\_%' ESCAPE '\'
ORDER BY CASE type WHEN 'table' THEN 0 ELSE 1 END, name`)
	if err != nil {
		return nil, err
	}
	type object struct{ typ, name, table, sql string }
	var objects []object
	for rows.Next() {
		var o object
		if err := rows.Scan(&o.typ, &o.name, &o.table, &o.sql); err != nil {
			return nil, errors.Join(err, rows.Close())
		}
		objects = append(objects, o)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	shadow, err := shadowTables(ctx, conn)
	if err != nil {
		return nil, err
	}
	s := &schemycro.Schema{}
	for _, o := range objects {
		if shadow[o.table] {
			continue // a table that a virtual table holds its rows in, or an index of it
		}
		switch o.typ {
		case "table":
			ts, err := tokenize(o.sql)
			if err != nil {
				return nil, fmt.Errorf("table %s: %w", o.name, err)
			}
			if len(ts) > 1 && ts[1].is("virtual") {
				v, err := parseVirtualTable(o.name, o.sql)
				if err != nil {
					return nil, fmt.Errorf("virtual table %s: %w", o.name, err)
				}
				s.VirtualTables = append(s.VirtualTables, v)
				continue
			}
			t, err := parseTable(o.name, o.sql)
			if err != nil {
				return nil, fmt.Errorf("table %s: %w", o.name, err)
			}
			s.Tables = append(s.Tables, t)
		case "index":
			if o.sql == "" {
				continue // an index that backs a constraint
			}
			t := s.Table(o.table)
			if t == nil {
				return nil, fmt.Errorf("index %s on unknown table %s", o.name, o.table)
			}
			ts, err := tokenize(o.sql)
			if err != nil {
				return nil, fmt.Errorf("index %s: %w", o.name, err)
			}
			t.Indexes = append(t.Indexes, &schemycro.Index{Name: o.name, Def: norm(ts), SQL: o.sql})
		case "view":
			ts, err := tokenize(o.sql)
			if err != nil {
				return nil, fmt.Errorf("view %s: %w", o.name, err)
			}
			s.Views = append(s.Views, &schemycro.View{Name: o.name, Def: norm(ts), SQL: o.sql})
		case "trigger":
			// After the tables and views, as sqlite_schema may list a trigger before its view.
		default:
			return nil, &schemycro.UnsupportedError{Kind: o.typ, Name: o.name}
		}
	}
	for _, t := range s.Tables {
		if err := crossCheck(ctx, conn, t); err != nil {
			return nil, fmt.Errorf("table %s: %w", t.Name, err)
		}
	}
	for _, v := range s.Views {
		uses, err := uses(s, v.SQL, v.Name)
		if err != nil {
			return nil, fmt.Errorf("view %s: %w", v.Name, err)
		}
		v.Uses = uses
	}
	for _, o := range objects {
		if o.typ != "trigger" {
			continue
		}
		if err := inspectTrigger(s, o.name, o.table, o.sql); err != nil {
			return nil, fmt.Errorf("trigger %s: %w", o.name, err)
		}
	}
	return s, nil
}

// uses returns the tables, virtual tables and views of s other than self that the statement sql
// names, sorted.
// SQLite records no dependencies, so any identifier that is the name of one counts, qualified by
// a schema or not, even where it names a column.
func uses(s *schemycro.Schema, sql, self string) ([]schemycro.Use, error) {
	ts, err := tokenize(sql)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, t := range ts {
		if t.str {
			continue
		}
		parts := []string{identName(t)}
		if !t.quoted {
			parts = strings.Split(parts[0], ".")
		}
		for _, p := range parts {
			names[strings.ToLower(p)] = true
		}
	}
	var out []schemycro.Use
	relations := make([]string, 0, len(s.Tables)+len(s.VirtualTables)+len(s.Views))
	for _, t := range s.Tables {
		relations = append(relations, t.Name)
	}
	for _, v := range s.VirtualTables {
		relations = append(relations, v.Name)
	}
	for _, w := range s.Views {
		relations = append(relations, w.Name)
	}
	slices.Sort(relations)
	for _, r := range relations {
		if r != self && names[strings.ToLower(r)] {
			out = append(out, schemycro.Use{Relation: r})
		}
	}
	return out, nil
}

// parseTable reads a table from its CREATE TABLE statement.
func parseTable(name, sql string) (*schemycro.Table, error) {
	ct, err := parseCreateTable(sql)
	if err != nil {
		return nil, err
	}
	t := &schemycro.Table{Name: name, Options: ct.options, SQL: sql}
	for _, c := range ct.columns {
		col, cons, err := parseColumn(sql, c)
		if err != nil {
			return nil, fmt.Errorf("column %s: %w", c[0].text, err)
		}
		t.Columns = append(t.Columns, col)
		t.Constraints = append(t.Constraints, cons...)
	}
	for _, c := range ct.constraints {
		k := &schemycro.Constraint{}
		if c[0].is("constraint") && len(c) > 2 {
			k.Name, c = identName(c[1]), c[2:]
		}
		switch {
		case c[0].is("primary"):
			k.Kind = schemycro.PrimaryKey
		case c[0].is("unique"):
			k.Kind = schemycro.Unique
		case c[0].is("check"):
			k.Kind = schemycro.Check
		case c[0].is("foreign"):
			k.Kind, k.References = schemycro.ForeignKey, fkTable(c)
		default:
			return nil, fmt.Errorf("unknown table constraint %q", norm(c))
		}
		k.Def = norm(c)
		t.Constraints = append(t.Constraints, k)
	}
	return t, nil
}

// parseColumn reads a column definition, with its name first, into the column and its column
// constraints.
func parseColumn(sql string, def []token) (*schemycro.Column, []*schemycro.Constraint, error) {
	col := &schemycro.Column{Name: identName(def[0]), SQL: sql[def[0].start:def[len(def)-1].end]}
	typ, cls, err := clauses(def[1:])
	if err != nil {
		return nil, nil, err
	}
	col.Type = norm(typ)
	var cons []*schemycro.Constraint
	var rest []string
	for _, c := range cls {
		name := ""
		if c[0].is("constraint") {
			name, c = identName(c[1]), c[2:]
		}
		k := &schemycro.Constraint{Name: name, Column: col.Name, Def: norm(c)}
		switch {
		case c[0].is("primary"):
			k.Kind = schemycro.PrimaryKey
		case c[0].is("unique"):
			k.Kind = schemycro.Unique
		case c[0].is("check"):
			k.Kind = schemycro.Check
		case c[0].is("references"):
			k.Kind, k.References = schemycro.ForeignKey, fkTable(c)
		}
		if k.Kind != "" {
			cons = append(cons, k)
			continue
		}
		if name != "" {
			rest = append(rest, "constraint "+name)
		}
		switch {
		case c[0].is("not"):
			col.NotNull = true
			if len(c) > 2 {
				rest = append(rest, norm(c))
			}
		case c[0].is("null"):
			if len(c) > 1 {
				rest = append(rest, norm(c))
			}
		case c[0].is("default"):
			col.Default = norm(c[1:])
		case c[0].is("collate"):
			col.Collation = strings.ToLower(norm(c[1:]))
		case c[0].is("generated"), c[0].is("as"):
			i := slices.IndexFunc(c, func(t token) bool { return t.is("(") })
			if i < 0 {
				return nil, nil, fmt.Errorf("a generated column without an expression")
			}
			end, err := group(c, i)
			if err != nil {
				return nil, nil, err
			}
			col.Generated = norm(c[i+1 : end-1])
			col.GeneratedStored = end < len(c) && c[end].is("stored")
		}
	}
	col.Def = strings.Join(rest, " ")
	return col, cons, nil
}

// crossCheck compares the parsed table with what the pragmas report, and takes the nullability
// of the columns from them: the columns, their nullability and generation, the indexes created by CREATE INDEX and their uniqueness and key
// columns, and the tables that the foreign keys reference.
func crossCheck(ctx context.Context, conn *sql.Conn, t *schemycro.Table) error {
	var names []string
	err := query(ctx, conn, `SELECT name, "notnull", hidden FROM pragma_table_xinfo(?) ORDER BY cid`, t.Name, func(rows *sql.Rows) error {
		var name string
		var notnull bool
		var hidden int
		if err := rows.Scan(&name, &notnull, &hidden); err != nil {
			return err
		}
		names = append(names, strings.ToLower(name))
		c := t.Column(strings.ToLower(name))
		if c == nil {
			return nil
		}
		// The pragma is the authority: a primary key column of a STRICT or WITHOUT ROWID
		// table is NOT NULL without saying so.
		if c.NotNull && !notnull {
			return fmt.Errorf("column %s: parsed NOT NULL, but SQLite has a nullable column", c.Name)
		}
		c.NotNull = notnull
		if gen := hidden == 2 || hidden == 3; gen != (c.Generated != "") || (gen && c.GeneratedStored != (hidden == 3)) {
			return fmt.Errorf("column %s: parsed generated %q (stored %v), but SQLite has hidden %d", c.Name, c.Generated, c.GeneratedStored, hidden)
		}
		return nil
	})
	if err != nil {
		return err
	}
	var parsed []string
	for _, c := range t.Columns {
		parsed = append(parsed, c.Name)
	}
	if !slices.Equal(names, parsed) {
		return fmt.Errorf("parsed columns %v, but SQLite has %v", parsed, names)
	}

	var indexes []string
	err = query(ctx, conn, `SELECT name, "unique" FROM pragma_index_list(?) WHERE origin = 'c' ORDER BY name`, t.Name, func(rows *sql.Rows) error {
		var name string
		var unique bool
		if err := rows.Scan(&name, &unique); err != nil {
			return err
		}
		indexes = append(indexes, name)
		if i := t.Index(name); i != nil {
			i.Unique = unique
		}
		return nil
	})
	if err != nil {
		return err
	}
	var parsedIdx []string
	for _, i := range t.Indexes {
		parsedIdx = append(parsedIdx, i.Name)
	}
	slices.Sort(parsedIdx)
	if !slices.Equal(indexes, parsedIdx) {
		return fmt.Errorf("parsed indexes %v, but SQLite has %v", parsedIdx, indexes)
	}
	for _, i := range t.Indexes {
		ts, err := tokenize(i.SQL)
		if err != nil {
			return err
		}
		err = query(ctx, conn, `SELECT name FROM pragma_index_xinfo(?) WHERE key AND cid >= 0`, i.Name, func(rows *sql.Rows) error {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			if !slices.ContainsFunc(ts, func(t token) bool { return !t.str && identName(t) == strings.ToLower(name) }) {
				return fmt.Errorf("index %s: SQLite has key column %s, which the statement does not name", i.Name, name)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	var refs []string
	err = query(ctx, conn, `SELECT DISTINCT id, "table" FROM pragma_foreign_key_list(?) ORDER BY id`, t.Name, func(rows *sql.Rows) error {
		var id int
		var table string
		if err := rows.Scan(&id, &table); err != nil {
			return err
		}
		refs = append(refs, strings.ToLower(table))
		return nil
	})
	if err != nil {
		return err
	}
	var parsedRefs []string
	for _, k := range t.Constraints {
		if k.Kind == schemycro.ForeignKey {
			parsedRefs = append(parsedRefs, strings.ToLower(k.References))
		}
	}
	slices.Sort(refs)
	slices.Sort(parsedRefs)
	if !slices.Equal(refs, parsedRefs) {
		return fmt.Errorf("parsed foreign keys to %v, but SQLite has %v", parsedRefs, refs)
	}
	return nil
}

func query(ctx context.Context, conn *sql.Conn, q, arg string, row func(*sql.Rows) error) error {
	rows, err := conn.QueryContext(ctx, q, arg)
	if err != nil {
		return err
	}
	for rows.Next() {
		if err := row(rows); err != nil {
			return errors.Join(err, rows.Close())
		}
	}
	return errors.Join(rows.Err(), rows.Close())
}

// Apply implements schemycro.Dialect. conn must be the only connection writing to the
// database. As SQLite requires, Apply turns foreign_keys off on conn outside the transaction and
// restores it afterwards. Before it commits, it runs PRAGMA foreign_key_check and rolls back if
// the plan increased the number of violations; violations present before the plan do not block
// it.
func (d *Dialect) Apply(ctx context.Context, conn *sql.Conn, p *schemycro.Plan) (err error) {
	if len(p.AfterCommit) > 0 {
		return errors.New("schemycro: SQLite runs no statements after the commit")
	}
	var fk bool
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	if fk {
		defer func() {
			_, e := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON")
			err = errors.Join(err, e)
		}()
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	before, err := violations(ctx, tx)
	if err != nil {
		return errors.Join(err, tx.Rollback())
	}
	for _, s := range p.Statements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", s, err), tx.Rollback())
		}
	}
	after, err := violations(ctx, tx)
	if err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if after > before {
		return errors.Join(fmt.Errorf("schemycro: the plan adds foreign-key violations (%d before, %d after)", before, after), tx.Rollback())
	}
	return tx.Commit()
}

func violations(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return 0, err
	}
	n := 0
	for rows.Next() {
		n++
	}
	return n, errors.Join(rows.Err(), rows.Close())
}

// selectAll returns the statement that reads every column of view.
func selectAll(view string) string { return "SELECT * FROM " + quoteIdent(view) }

// insertDefaults returns the statement that inserts a row of default values into table.
func insertDefaults(table string) string {
	return "INSERT INTO " + quoteIdent(table) + " DEFAULT VALUES"
}

// quoteIdent returns s as a quoted identifier: in double quotes, each double quote doubled, so
// that the database reads it as exactly s and nothing after it (FuzzQuoteIdent). A name holding
// NUL makes the statement fail.
func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

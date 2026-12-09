// SPDX-License-Identifier: MIT

// Package postgres is the PostgreSQL dialect of schemycro, for the versions of PostgreSQL that
// the README lists.
//
// It reads pg_catalog in canonical form (format_type, pg_get_expr, pg_get_constraintdef,
// pg_get_indexdef) with the search path set to the inspected schema, so that the names of its
// objects come out unqualified and two schemas compare equal. The plan relies on the same
// search path, which Apply sets.
package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/internal/seal"
)

// Dialect is the PostgreSQL dialect for the tables of one schema.
type Dialect struct {
	schema string
	// online reports whether the dialect makes online plans (see Online), and lockTimeout is the
	// lock_timeout of their statements.
	online      bool
	lockTimeout time.Duration
}

var _ schemycro.Dialect = (*Dialect)(nil)

// Sealed implements schemycro.Dialect. It does nothing.
func (d *Dialect) Sealed(seal.Token) {}

// Option is an option of New.
type Option func(*Dialect)

// Online makes the dialect's plans online: they keep the tables they change readable and
// writable while they run, as far as PostgreSQL allows, with statements that run after the
// transaction commits (schemycro.Plan.AfterCommit). An online plan is not all or nothing: if a
// statement after the commit fails, what ran before it stays, and inspecting and planning again
// brings the database the rest of the way. Each statement of the plan fails, rather than waits,
// when it cannot take a lock within lockTimeout; zero leaves lock_timeout as the connection has
// it.
func Online(lockTimeout time.Duration) Option {
	return func(d *Dialect) { d.online, d.lockTimeout = true, lockTimeout }
}

// New returns the dialect for the tables of schema, such as "public", with opts.
func New(schema string, opts ...Option) *Dialect {
	d := &Dialect{schema: schema}
	for _, o := range opts {
		o(d)
	}
	return d
}

// querier runs queries; *sql.Tx satisfies it.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// setSearchPath is the statement that puts schema first in the search path for the current
// transaction, with public after it for the extensions.
func setSearchPath(schema string) string {
	if schema == "public" {
		return "SET LOCAL search_path TO public"
	}
	return "SET LOCAL search_path TO " + quoteIdent(schema) + ", public"
}

// Inspect implements schemycro.Dialect. It reads the schema in a read-only transaction, so that
// the search path of conn does not change.
func (d *Dialect) Inspect(ctx context.Context, conn *sql.Conn) (*schemycro.Schema, error) {
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	s, err := inspect(ctx, tx, d.schema)
	if err != nil {
		return nil, errors.Join(err, tx.Rollback())
	}
	return s, tx.Commit()
}

// Desired implements schemycro.Dialect. dev is any connection to a database where the caller
// may create a schema, such as the target database. In one transaction, Desired creates a schema
// with a unique name, runs ddl with the search path set to it and public (which holds the
// extensions), and inspects it; it then rolls the transaction back, which drops the schema
// whether or not the calls succeeded. The returned schema is named as the target schema.
func (d *Dialect) Desired(ctx context.Context, dev *sql.Conn, ddl string) (*schemycro.Schema, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	name := "schemycro_" + hex.EncodeToString(b)
	tx, err := dev.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	s, err := func() (*schemycro.Schema, error) {
		if _, err := tx.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(name)); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, setSearchPath(name)); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, ddl); err != nil {
			return nil, fmt.Errorf("desired schema: %w", err)
		}
		return inspect(ctx, tx, name)
	}()
	if err := errors.Join(err, tx.Rollback()); err != nil {
		return nil, err
	}
	s.Name = d.schema
	return s, nil
}

// Diff implements schemycro.Dialect.
func (d *Dialect) Diff(current, desired *schemycro.Schema) []schemycro.Change {
	return diff.Changes(current, desired)
}

// Apply implements schemycro.Dialect. It sets the search path to the dialect's schema and
// public, and for an online dialect lock_timeout, for the transaction and for the statements
// after it; the connection gets its own settings back.
func (d *Dialect) Apply(ctx context.Context, conn *sql.Conn, p *schemycro.Plan) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, s := range append(d.settings(), p.Statements...) {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", s, err), tx.Rollback())
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(p.AfterCommit) == 0 {
		return nil
	}
	var path, timeout string
	err = conn.QueryRowContext(ctx, "SELECT current_setting('search_path'), current_setting('lock_timeout')").Scan(&path, &timeout)
	if err != nil {
		return err
	}
	// set_config with false sets the parameter for the session.
	restore := func() error {
		_, err := conn.ExecContext(context.WithoutCancel(ctx),
			"SELECT set_config('search_path', $1, false), set_config('lock_timeout', $2, false)", path, timeout)
		return err
	}
	var session []string
	for _, s := range d.settings() {
		session = append(session, strings.Replace(s, "SET LOCAL ", "SET ", 1))
	}
	for _, s := range append(session, p.AfterCommit...) {
		if _, err := conn.ExecContext(ctx, s); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", s, err), restore())
		}
	}
	return restore()
}

// settings returns the statements that set, for the transaction, the search path to the
// dialect's schema and public, and for an online dialect lock_timeout.
func (d *Dialect) settings() []string {
	out := []string{setSearchPath(d.schema)}
	if d.online && d.lockTimeout > 0 {
		out = append(out, "SET LOCAL lock_timeout = "+strconv.FormatInt(max(d.lockTimeout.Milliseconds(), 1), 10))
	}
	return out
}

func inspect(ctx context.Context, q querier, name string) (*schemycro.Schema, error) {
	if _, err := q.ExecContext(ctx, setSearchPath(name)); err != nil {
		return nil, err
	}
	if err := unsupported(ctx, q, name); err != nil {
		return nil, err
	}
	s := &schemycro.Schema{Name: name}
	tables := map[string]*schemycro.Table{}
	// The storage parameters are sorted and joined in SQL, as database/sql scans no arrays.
	err := scan(ctx, q, `
SELECT c.relname, c.relpersistence = 'u',
       COALESCE((SELECT string_agg(o, E'\n' ORDER BY o COLLATE "C") FROM (
         SELECT unnest(c.reloptions) AS o UNION ALL SELECT 'toast.' || unnest(tc.reloptions)) p), ''),
       CASE c.relreplident WHEN 'f' THEN 'full' WHEN 'n' THEN 'nothing'
         WHEN 'i' THEN 'index ' || COALESCE((SELECT i.relname::text FROM pg_index x
           JOIN pg_class i ON i.oid = x.indexrelid WHERE x.indrelid = c.oid AND x.indisreplident), '')
         ELSE '' END,
       COALESCE(pg_get_partkeydef(c.oid), ''),
       COALESCE((SELECT pc.relname::text FROM pg_inherits h JOIN pg_class pc ON pc.oid = h.inhparent
                 WHERE h.inhrelid = c.oid AND c.relispartition), ''),
       CASE WHEN c.relispartition THEN pg_get_expr(c.relpartbound, c.oid) ELSE '' END
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_class tc ON tc.oid = c.reltoastrelid
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') ORDER BY c.relname`, name, func(rows *sql.Rows) error {
		t := &schemycro.Table{}
		var parameters string
		if err := rows.Scan(&t.Name, &t.Unlogged, &parameters, &t.ReplicaIdentity, &t.PartitionBy, &t.PartitionOf, &t.PartitionBound); err != nil {
			return err
		}
		if parameters != "" {
			t.Parameters = strings.Split(parameters, "\n")
		}
		var options []string
		if t.Unlogged {
			options = append(options, "unlogged")
		}
		options = append(options, t.Parameters...)
		if t.ReplicaIdentity != "" {
			options = append(options, "replica identity "+t.ReplicaIdentity)
		}
		t.Options = strings.Join(options, ", ")
		s.Tables = append(s.Tables, t)
		tables[t.Name] = t
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = scan(ctx, q, `
SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod), a.attnotnull,
       COALESCE(pg_get_expr(d.adbin, d.adrelid), ''), a.attgenerated::text, a.attidentity::text,
       COALESCE((SELECT 'INCREMENT BY ' || s.seqincrement || ' MINVALUE ' || s.seqmin || ' MAXVALUE ' || s.seqmax ||
                        ' START WITH ' || s.seqstart || ' CACHE ' || s.seqcache ||
                        CASE WHEN s.seqcycle THEN ' CYCLE' ELSE ' NO CYCLE' END
                 FROM pg_depend di JOIN pg_sequence s ON s.seqrelid = di.objid
                 WHERE di.classid = 'pg_class'::regclass AND di.refclassid = 'pg_class'::regclass
                   AND di.refobjid = a.attrelid AND di.refobjsubid = a.attnum AND di.deptype = 'i'), ''),
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation THEN co.collname ELSE '' END,
       CASE WHEN a.attstorage = t.typstorage THEN ''
         ELSE CASE a.attstorage WHEN 'p' THEN 'plain' WHEN 'e' THEN 'external' WHEN 'm' THEN 'main' ELSE 'extended' END
       END,
       CASE a.attcompression WHEN 'p' THEN 'pglz' WHEN 'l' THEN 'lz4' ELSE '' END,
       COALESCE(a.attstattarget::text, ''),
       `+attOptions("a")+`
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum`, name, func(rows *sql.Rows) error {
		var table, generated, identity, parameters string
		c := &schemycro.Column{}
		err := rows.Scan(&table, &c.Name, &c.Type, &c.NotNull, &c.Default, &generated, &identity, &c.IdentityOptions, &c.Collation,
			&c.Storage, &c.Compression, &c.Statistics, &parameters)
		if err != nil {
			return err
		}
		if parameters != "" {
			c.Parameters = strings.Split(parameters, "\n")
		}
		switch identity {
		case "a":
			c.Identity = "ALWAYS"
		case "d":
			c.Identity = "BY DEFAULT"
		}
		if generated != "" {
			c.Generated, c.GeneratedStored, c.Default = c.Default, generated == "s", ""
		}
		tables[table].Columns = append(tables[table].Columns, c)
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = scan(ctx, q, `
SELECT c.relname, a.attname, r.attname
FROM pg_attrdef d
JOIN pg_class c ON c.oid = d.adrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
JOIN pg_depend dp ON dp.classid = 'pg_attrdef'::regclass AND dp.objid = d.oid
  AND dp.refclassid = 'pg_class'::regclass AND dp.refobjid = d.adrelid AND dp.refobjsubid > 0
JOIN pg_attribute r ON r.attrelid = d.adrelid AND r.attnum = dp.refobjsubid
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') AND a.attgenerated <> ''
ORDER BY c.relname, a.attname, r.attname`, name, func(rows *sql.Rows) error {
		var table, column, uses string
		if err := rows.Scan(&table, &column, &uses); err != nil {
			return err
		}
		c := tables[table].Column(column)
		c.Uses = append(c.Uses, uses)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// NOT NULL constraints (contype n) are read as attnotnull.
	err = scan(ctx, q, `
SELECT c.relname, con.conname, con.contype::text, pg_get_constraintdef(con.oid), COALESCE(r.relname, ''),
       CASE WHEN con.contype IN ('p', 'u') THEN pg_get_indexdef(con.conindid) ELSE '' END, quote_ident(n.nspname),
       con.conparentid <> 0 OR con.coninhcount > 0
FROM pg_constraint con
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_class r ON r.oid = con.confrelid
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') AND con.contype IN ('p', 'u', 'c', 'f', 'x')
  -- The foreign keys PostgreSQL adds to a table for each partition of the table it references.
  AND NOT EXISTS (SELECT 1 FROM pg_constraint pc WHERE pc.oid = con.conparentid AND pc.conrelid = con.conrelid)
ORDER BY c.relname, con.conname`, name, func(rows *sql.Rows) error {
		var table, kind, qualifier string
		k := &schemycro.Constraint{}
		if err := rows.Scan(&table, &k.Name, &kind, &k.Def, &k.References, &k.Index, &qualifier, &k.Inherited); err != nil {
			return err
		}
		k.Index = indexDef(k.Index, qualifier)
		switch kind {
		case "p":
			k.Kind = schemycro.PrimaryKey
		case "u":
			k.Kind = schemycro.Unique
		case "c":
			k.Kind = schemycro.Check
		case "f":
			k.Kind = schemycro.ForeignKey
		default:
			k.Kind = schemycro.Exclusion
		}
		tables[table].Constraints = append(tables[table].Constraints, k)
		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := inspectViews(ctx, q, s); err != nil {
		return nil, err
	}

	err = scan(ctx, q, `
SELECT t.relname, i.relname, x.indisunique, pg_get_indexdef(x.indexrelid), quote_ident(n.nspname), NOT x.indisvalid,
       EXISTS (SELECT 1 FROM pg_inherits h WHERE h.inhrelid = x.indexrelid)
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = $1 AND `+own("t")+` AND t.relkind IN ('r', 'm', 'p') AND NOT EXISTS (
  SELECT 1 FROM pg_constraint con
  WHERE con.conindid = x.indexrelid AND con.conrelid = x.indrelid AND con.contype IN ('p', 'u', 'x'))
ORDER BY t.relname, i.relname`, name, func(rows *sql.Rows) error {
		var table, qualifier string
		ix := &schemycro.Index{}
		if err := rows.Scan(&table, &ix.Name, &ix.Unique, &ix.Def, &qualifier, &ix.Invalid, &ix.Inherited); err != nil {
			return err
		}
		ix.Def = indexDef(ix.Def, qualifier)
		if t := tables[table]; t != nil {
			t.Indexes = append(t.Indexes, ix)
		} else {
			m := s.MaterializedView(table)
			m.Indexes = append(m.Indexes, ix)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := inspectTriggers(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectStatistics(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectPolicies(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectRules(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectCollations(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectOperators(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectTextSearch(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectConversions(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectDomains(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectTypes(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectRanges(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectEnums(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectBaseTypes(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectSequences(ctx, q, s); err != nil {
		return nil, err
	}
	// After the tables, views and indexes, as it records which of them call a function.
	if err := inspectFunctions(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectComments(ctx, q, s); err != nil {
		return nil, err
	}
	if err := inspectPrivileges(ctx, q, s); err != nil {
		return nil, err
	}
	return s, nil
}

// inspectViews reads the views and the materialized views of the schema s.Name into s: their
// query, options and columns, and what they read in the schema.
func inspectViews(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT c.relname, c.relkind::text, pg_get_viewdef(c.oid),
       COALESCE((SELECT string_agg(o, ', ' ORDER BY o COLLATE "C") FROM unnest(c.reloptions) o), '')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('v', 'm') ORDER BY c.relname`, s.Name, func(rows *sql.Rows) error {
		v := &schemycro.View{}
		var kind string
		if err := rows.Scan(&v.Name, &kind, &v.Def, &v.Options); err != nil {
			return err
		}
		v.Def = strings.TrimSuffix(strings.TrimSpace(v.Def), ";")
		if kind == "m" {
			s.MaterializedViews = append(s.MaterializedViews, &schemycro.MaterializedView{View: *v})
		} else {
			s.Views = append(s.Views, v)
		}
		return nil
	})
	if err != nil {
		return err
	}
	view := func(name string) *schemycro.View {
		if v := s.View(name); v != nil {
			return v
		}
		return &s.MaterializedView(name).View
	}

	err = scan(ctx, q, `
SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation THEN co.collname ELSE '' END,
       CASE WHEN a.attstorage = t.typstorage THEN ''
         ELSE CASE a.attstorage WHEN 'p' THEN 'plain' WHEN 'e' THEN 'external' WHEN 'm' THEN 'main' ELSE 'extended' END
       END,
       CASE a.attcompression WHEN 'p' THEN 'pglz' WHEN 'l' THEN 'lz4' ELSE '' END,
       COALESCE(a.attstattarget::text, ''),
       `+attOptions("a")+`
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('v', 'm') AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum`, s.Name, func(rows *sql.Rows) error {
		var name, parameters string
		c := &schemycro.Column{}
		if err := rows.Scan(&name, &c.Name, &c.Type, &c.Collation, &c.Storage, &c.Compression, &c.Statistics, &parameters); err != nil {
			return err
		}
		if parameters != "" {
			c.Parameters = strings.Split(parameters, "\n")
		}
		v := view(name)
		v.Columns = append(v.Columns, c)
		return nil
	})
	if err != nil {
		return err
	}

	// The rule that defines a view's query depends on the relations and the columns it reads.
	err = scan(ctx, q, `
SELECT DISTINCT v.relname, r.relname, COALESCE(a.attname, '')
FROM pg_rewrite rw
JOIN pg_class v ON v.oid = rw.ev_class
JOIN pg_namespace n ON n.oid = v.relnamespace
JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = rw.oid AND d.refclassid = 'pg_class'::regclass
JOIN pg_class r ON r.oid = d.refobjid
LEFT JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
WHERE n.nspname = $1 AND `+own("v")+` AND v.relkind IN ('v', 'm') AND rw.rulename = '_RETURN'
  AND r.relnamespace = n.oid AND r.oid <> v.oid
ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		var name string
		var u schemycro.Use
		if err := rows.Scan(&name, &u.Relation, &u.Column); err != nil {
			return err
		}
		v := view(name)
		v.Uses = append(v.Uses, u)
		return nil
	})
	return err
}

// attOptions returns the SQL expression of the options of the column a, an alias of
// pg_attribute, sorted and joined by newlines, without the internal options PostgreSQL keeps
// there itself, prefixed pg_: pg_attver, from 17.12, 18.7 and 19, differs between two databases
// built from the same DDL.
func attOptions(a string) string {
	return `COALESCE((SELECT string_agg(o, E'\n' ORDER BY o COLLATE "C") FROM unnest(` + a + `.attoptions) o
         WHERE o NOT LIKE 'pg\_%'), '')`
}

// indexDef returns the CREATE INDEX statement def, as pg_get_indexdef writes it, without the
// schema qualifier that it puts on the table whatever the search path, and without ONLY, which
// it writes for the index of a partitioned table and which would leave its partitions without
// the index.
func indexDef(def, qualifier string) string {
	def = strings.Replace(def, " ON ONLY ", " ON ", 1)
	return strings.Replace(def, " ON "+qualifier+".", " ON ", 1)
}

// own returns the SQL condition that the relation of pg_class aliased alias is not a member of
// an extension: the extension creates it, so the dialect neither reads nor refuses it.
func own(alias string) string {
	return "NOT EXISTS (SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_class'::regclass AND x.objid = " +
		alias + ".oid AND x.deptype = 'e')"
}

// unsupported returns an *schemycro.UnsupportedError for the first object of the schema that
// the library does not handle, other than the members of an extension: foreign tables, the
// members of an operator family that belong to none of its classes, text search parsers and
// templates, tables with inheritance other than partitions, partitions of a table of another
// schema, and columns of a partition whose default or generation expression, NOT NULL, storage,
// compression, statistics target or options are not those of its partitioned table.
func unsupported(ctx context.Context, q querier, name string) error {
	var found *schemycro.UnsupportedError
	// parts is materialized so that pg_get_expr reads only the defaults of the schema's
	// partitions: evaluated before the schema is filtered, it can read those of an object that
	// another session is dropping, and fail.
	err := scan(ctx, q, `
WITH parts AS MATERIALIZED (
  SELECT c.relname || '.' || a.attname AS object, a.attrelid, a.attnum, pa.attrelid AS parent, pa.attnum AS parentnum,
         a.attnotnull <> pa.attnotnull OR a.attstorage <> pa.attstorage
         OR a.attcompression <> pa.attcompression OR a.attstattarget IS DISTINCT FROM pa.attstattarget
         OR `+attOptions("a")+` <> `+attOptions("pa")+` AS differs
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_inherits h ON h.inhrelid = c.oid
  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
  JOIN pg_attribute pa ON pa.attrelid = h.inhparent AND pa.attname = a.attname
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relispartition)
SELECT kind, object FROM (
  SELECT 'foreign table' AS kind, c.relname::text AS object
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'f'
  UNION ALL
  SELECT 'partition of a table of another schema', c.relname::text
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_inherits h ON h.inhrelid = c.oid
  JOIN pg_class pc ON pc.oid = h.inhparent
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relispartition AND pc.relnamespace <> c.relnamespace
  UNION ALL
  SELECT 'partition column', object FROM parts
  WHERE differs
    OR (SELECT pg_get_expr(d.adbin, d.adrelid) FROM pg_attrdef d WHERE d.adrelid = parts.attrelid AND d.adnum = parts.attnum)
      IS DISTINCT FROM (SELECT pg_get_expr(d.adbin, d.adrelid) FROM pg_attrdef d WHERE d.adrelid = parts.parent AND d.adnum = parts.parentnum)
  UNION ALL
  SELECT 'operator family member', o.opfname::text
  FROM pg_opfamily o JOIN pg_namespace n ON n.oid = o.opfnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_opfamily'::regclass AND x.objid = o.oid AND x.deptype = 'e')
    AND (EXISTS (
      SELECT 1 FROM pg_amop m WHERE m.amopfamily = o.oid AND NOT EXISTS (
        SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_amop'::regclass AND x.objid = m.oid
          AND x.refclassid = 'pg_opclass'::regclass))
    OR EXISTS (
      SELECT 1 FROM pg_amproc m WHERE m.amprocfamily = o.oid AND NOT EXISTS (
        SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_amproc'::regclass AND x.objid = m.oid
          AND x.refclassid = 'pg_opclass'::regclass)))
  UNION ALL
  SELECT 'text search parser', o.prsname::text
  FROM pg_ts_parser o JOIN pg_namespace n ON n.oid = o.prsnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_parser'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'text search template', o.tmplname::text
  FROM pg_ts_template o JOIN pg_namespace n ON n.oid = o.tmplnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_template'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT k.kind, c.relname::text
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace,
  LATERAL (VALUES
    ('table inheritance', EXISTS (SELECT 1 FROM pg_inherits i
      WHERE i.inhrelid = c.oid AND NOT c.relispartition OR i.inhparent = c.oid AND c.relkind <> 'p'))
  ) AS k(kind, found)
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') AND k.found
) o ORDER BY kind, object LIMIT 1`, name, func(rows *sql.Rows) error {
		found = &schemycro.UnsupportedError{}
		return rows.Scan(&found.Kind, &found.Name)
	})
	if err != nil {
		return err
	}
	if found != nil {
		return found
	}
	return nil
}

func scan(ctx context.Context, q querier, query, name string, row func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, name)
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

// quoteIdent returns s as a quoted identifier: in double quotes, each double quote doubled, so
// that the database reads it as exactly s and nothing after it (FuzzQuoteIdent). A name holding
// NUL makes the statement fail. PostgreSQL cuts an identifier longer than 63 bytes;
// the names schemycro quotes come from the catalog, where they are already cut.
func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// quoteLiteral quotes s as a string literal.
func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// SPDX-License-Identifier: MIT

// Package postgres is the PostgreSQL dialect of schemycro, for PostgreSQL 18.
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
	"strings"

	"github.com/mycroblog/schemycro"
)

// Dialect is the PostgreSQL dialect for the tables of one schema.
type Dialect struct {
	schema string
}

var _ schemycro.Dialect = (*Dialect)(nil)

// New returns the dialect for the tables of schema, such as "public".
func New(schema string) *Dialect { return &Dialect{schema: schema} }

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

// Diff implements schemycro.Dialect with schemycro.Diff.
func (d *Dialect) Diff(current, desired *schemycro.Schema) []schemycro.Change {
	return schemycro.Diff(current, desired)
}

// Apply implements schemycro.Dialect. It sets the search path to the dialect's schema and
// public for the transaction.
func (d *Dialect) Apply(ctx context.Context, conn *sql.Conn, p *schemycro.Plan) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, setSearchPath(d.schema)); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	for _, s := range p.Statements {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return errors.Join(fmt.Errorf("%s: %w", s, err), tx.Rollback())
		}
	}
	return tx.Commit()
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
	err := scan(ctx, q, `
SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind = 'r' ORDER BY c.relname`, name, func(rows *sql.Rows) error {
		t := &schemycro.Table{}
		if err := rows.Scan(&t.Name); err != nil {
			return err
		}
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
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation THEN co.collname ELSE '' END
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND c.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum`, name, func(rows *sql.Rows) error {
		var table, generated, identity string
		c := &schemycro.Column{}
		if err := rows.Scan(&table, &c.Name, &c.Type, &c.NotNull, &c.Default, &generated, &identity, &c.Collation); err != nil {
			return err
		}
		if identity != "" {
			return &schemycro.UnsupportedError{Kind: "identity column", Name: table + "." + c.Name}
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
WHERE n.nspname = $1 AND c.relkind = 'r' AND a.attgenerated <> ''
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
SELECT c.relname, con.conname, con.contype::text, pg_get_constraintdef(con.oid), COALESCE(r.relname, '')
FROM pg_constraint con
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_class r ON r.oid = con.confrelid
WHERE n.nspname = $1 AND c.relkind = 'r' AND con.contype IN ('p', 'u', 'c', 'f', 'x')
ORDER BY c.relname, con.conname`, name, func(rows *sql.Rows) error {
		var table, kind string
		k := &schemycro.Constraint{}
		if err := rows.Scan(&table, &k.Name, &kind, &k.Def, &k.References); err != nil {
			return err
		}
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
			return &schemycro.UnsupportedError{Kind: "exclusion constraint", Name: table + "." + k.Name}
		}
		tables[table].Constraints = append(tables[table].Constraints, k)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return s, scan(ctx, q, `
SELECT t.relname, i.relname, x.indisunique, pg_get_indexdef(x.indexrelid), quote_ident(n.nspname)
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = $1 AND t.relkind = 'r' AND NOT EXISTS (
  SELECT 1 FROM pg_constraint con
  WHERE con.conindid = x.indexrelid AND con.conrelid = x.indrelid AND con.contype IN ('p', 'u', 'x'))
ORDER BY t.relname, i.relname`, name, func(rows *sql.Rows) error {
		var table, qualifier string
		ix := &schemycro.Index{}
		if err := rows.Scan(&table, &ix.Name, &ix.Unique, &ix.Def, &qualifier); err != nil {
			return err
		}
		// pg_get_indexdef qualifies the table whatever the search path.
		ix.Def = strings.Replace(ix.Def, " ON "+qualifier+".", " ON ", 1)
		tables[table].Indexes = append(tables[table].Indexes, ix)
		return nil
	})
}

// unsupported returns an *schemycro.UnsupportedError for the first object of the schema that
// the library does not handle: views, materialized views, sequences, partitioned and foreign
// tables, types of its own (enums, domains, and others), and triggers. Identity columns and
// exclusion constraints are found as the columns and constraints are read.
func unsupported(ctx context.Context, q querier, name string) error {
	var found *schemycro.UnsupportedError
	err := scan(ctx, q, `
SELECT kind, object FROM (
  SELECT CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized view' WHEN 'S' THEN 'sequence'
           WHEN 'p' THEN 'partitioned table' WHEN 'f' THEN 'foreign table' ELSE 'type' END AS kind,
         c.relname::text AS object
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND c.relkind IN ('v', 'm', 'S', 'p', 'f', 'c')
    -- The sequence of an identity column is reported as the identity column.
    AND NOT (c.relkind = 'S' AND EXISTS (
      SELECT 1 FROM pg_depend dp WHERE dp.classid = 'pg_class'::regclass AND dp.objid = c.oid AND dp.deptype = 'i'))
  UNION ALL
  SELECT CASE t.typtype WHEN 'e' THEN 'enum' WHEN 'd' THEN 'domain' ELSE 'type' END, t.typname::text
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE n.nspname = $1 AND t.typrelid = 0
    AND NOT EXISTS (SELECT 1 FROM pg_type e WHERE e.typarray = t.oid)
    AND NOT EXISTS (SELECT 1 FROM pg_range r WHERE r.rngmultitypid = t.oid)
  UNION ALL
  SELECT 'trigger', c.relname || '.' || tg.tgname
  FROM pg_trigger tg JOIN pg_class c ON c.oid = tg.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND NOT tg.tgisinternal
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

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
	"slices"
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
	// The storage parameters are sorted and joined in SQL, as database/sql scans no arrays.
	err := scan(ctx, q, `
SELECT c.relname, c.relpersistence = 'u',
       COALESCE((SELECT string_agg(o, E'\n' ORDER BY o COLLATE "C") FROM (
         SELECT unnest(c.reloptions) AS o UNION ALL SELECT 'toast.' || unnest(tc.reloptions)) p), ''),
       CASE c.relreplident WHEN 'f' THEN 'full' WHEN 'n' THEN 'nothing'
         WHEN 'i' THEN 'index ' || COALESCE((SELECT i.relname::text FROM pg_index x
           JOIN pg_class i ON i.oid = x.indexrelid WHERE x.indrelid = c.oid AND x.indisreplident), '')
         ELSE '' END
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_class tc ON tc.oid = c.reltoastrelid
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'r' ORDER BY c.relname`, name, func(rows *sql.Rows) error {
		t := &schemycro.Table{}
		var parameters string
		if err := rows.Scan(&t.Name, &t.Unlogged, &parameters, &t.ReplicaIdentity); err != nil {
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
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation THEN co.collname ELSE '' END,
       CASE WHEN a.attstorage = t.typstorage THEN ''
         ELSE CASE a.attstorage WHEN 'p' THEN 'plain' WHEN 'e' THEN 'external' WHEN 'm' THEN 'main' ELSE 'extended' END
       END,
       CASE a.attcompression WHEN 'p' THEN 'pglz' WHEN 'l' THEN 'lz4' ELSE '' END,
       COALESCE(a.attstattarget::text, ''),
       COALESCE((SELECT string_agg(o, E'\n' ORDER BY o COLLATE "C") FROM unnest(a.attoptions) o), '')
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum`, name, func(rows *sql.Rows) error {
		var table, generated, identity, parameters string
		c := &schemycro.Column{}
		err := rows.Scan(&table, &c.Name, &c.Type, &c.NotNull, &c.Default, &generated, &identity, &c.Collation,
			&c.Storage, &c.Compression, &c.Statistics, &parameters)
		if err != nil {
			return err
		}
		if parameters != "" {
			c.Parameters = strings.Split(parameters, "\n")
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
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'r' AND a.attgenerated <> ''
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
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'r' AND con.contype IN ('p', 'u', 'c', 'f', 'x')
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
SELECT t.relname, i.relname, x.indisunique, pg_get_indexdef(x.indexrelid), quote_ident(n.nspname)
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
WHERE n.nspname = $1 AND `+own("t")+` AND t.relkind IN ('r', 'm') AND NOT EXISTS (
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
	// After the tables, views and indexes, as it records which of them call a function.
	if err := inspectFunctions(ctx, q, s); err != nil {
		return nil, err
	}
	return s, nil
}

// inspectViews reads the views and the materialized views of the schema s.Name into s: their
// query, options and columns, what they read in the schema, and what Restore needs.
func inspectViews(ctx context.Context, q querier, s *schemycro.Schema) error {
	kinds := map[string]string{} // the word of statements by name: VIEW or MATERIALIZED VIEW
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
			kinds[v.Name] = "MATERIALIZED VIEW"
			s.MaterializedViews = append(s.MaterializedViews, &schemycro.MaterializedView{View: *v})
		} else {
			kinds[v.Name] = "VIEW"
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
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation THEN co.collname ELSE '' END
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_type t ON t.oid = a.atttypid
LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('v', 'm') AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY c.relname, a.attnum`, s.Name, func(rows *sql.Rows) error {
		var name string
		c := &schemycro.Column{}
		if err := rows.Scan(&name, &c.Name, &c.Type, &c.Collation); err != nil {
			return err
		}
		v := view(name)
		v.Columns = append(v.Columns, c)
		return nil
	})
	if err != nil {
		return err
	}

	// A view's rule depends on the relations and the columns it reads.
	err = scan(ctx, q, `
SELECT DISTINCT v.relname, r.relname, COALESCE(a.attname, '')
FROM pg_rewrite rw
JOIN pg_class v ON v.oid = rw.ev_class
JOIN pg_namespace n ON n.oid = v.relnamespace
JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = rw.oid AND d.refclassid = 'pg_class'::regclass
JOIN pg_class r ON r.oid = d.refobjid
LEFT JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
WHERE n.nspname = $1 AND `+own("v")+` AND v.relkind IN ('v', 'm') AND r.relnamespace = n.oid AND r.oid <> v.oid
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
	if err != nil {
		return err
	}

	// The owner and the comment, quoted by PostgreSQL.
	err = scan(ctx, q, `
SELECT c.relname, quote_ident(pg_get_userbyid(c.relowner)), c.relacl IS NOT NULL,
       COALESCE(quote_literal(obj_description(c.oid, 'pg_class')), '')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('v', 'm') ORDER BY c.relname`, s.Name, func(rows *sql.Rows) error {
		var name, owner, comment string
		var acl bool
		if err := rows.Scan(&name, &owner, &acl, &comment); err != nil {
			return err
		}
		v := view(name)
		quoted := quoteIdent(name)
		v.Restore = append(v.Restore, "ALTER "+kinds[name]+" "+quoted+" OWNER TO "+owner)
		if acl {
			// The view had privileges other than its owner's default ones: they replace those.
			v.Restore = append(v.Restore, "REVOKE ALL ON TABLE "+quoted+" FROM PUBLIC, "+owner)
		}
		if comment != "" {
			v.Restore = append(v.Restore, "COMMENT ON "+kinds[name]+" "+quoted+" IS "+comment)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// The privileges, as granted by the owner.
	return scan(ctx, q, `
SELECT c.relname, CASE WHEN e.grantee = 0 THEN 'PUBLIC' ELSE quote_ident(pg_get_userbyid(e.grantee)) END,
       e.privilege_type, e.is_grantable
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace, aclexplode(c.relacl) e
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('v', 'm') ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		var name, grantee, privilege string
		var grantable bool
		if err := rows.Scan(&name, &grantee, &privilege, &grantable); err != nil {
			return err
		}
		stmt := "GRANT " + privilege + " ON TABLE " + quoteIdent(name) + " TO " + grantee
		if grantable {
			stmt += " WITH GRANT OPTION"
		}
		v := view(name)
		// After the owner and the revocation, before the comment.
		i := len(v.Restore)
		if i > 0 && strings.HasPrefix(v.Restore[i-1], "COMMENT ON ") {
			i--
		}
		v.Restore = slices.Insert(v.Restore, i, stmt)
		return nil
	})
}

// own returns the SQL condition that the relation of pg_class aliased alias is not a member of
// an extension: the extension creates it, so the dialect neither reads nor refuses it.
func own(alias string) string {
	return "NOT EXISTS (SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_class'::regclass AND x.objid = " +
		alias + ".oid AND x.deptype = 'e')"
}

// unsupported returns an *schemycro.UnsupportedError for the first object of the schema that
// the library does not handle, other than the members of an extension: sequences, partitioned
// and foreign tables, types of its own (enums, domains, and others), collations, operators,
// operator classes and families, text search objects, conversions, policies, rules other than a view's own; tables with row-level security or inheritance; and
// columns of materialized views with a storage, compression, statistics target or options other
// than the default. Identity columns are found as the columns are read.
func unsupported(ctx context.Context, q querier, name string) error {
	var found *schemycro.UnsupportedError
	err := scan(ctx, q, `
SELECT kind, object FROM (
  SELECT CASE c.relkind WHEN 'S' THEN 'sequence'
           WHEN 'p' THEN 'partitioned table' WHEN 'f' THEN 'foreign table' ELSE 'type' END AS kind,
         c.relname::text AS object
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('S', 'p', 'f', 'c')
    -- The sequence of an identity column is reported as the identity column.
    AND NOT (c.relkind = 'S' AND EXISTS (
      SELECT 1 FROM pg_depend dp WHERE dp.classid = 'pg_class'::regclass AND dp.objid = c.oid AND dp.deptype = 'i'))
  UNION ALL
  SELECT CASE t.typtype WHEN 'e' THEN 'enum' WHEN 'd' THEN 'domain' ELSE 'type' END, t.typname::text
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE n.nspname = $1 AND t.typrelid = 0
    AND NOT EXISTS (SELECT 1 FROM pg_type e WHERE e.typarray = t.oid)
    AND NOT EXISTS (SELECT 1 FROM pg_range r WHERE r.rngmultitypid = t.oid)
    AND NOT EXISTS (
      SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'collation', o.collname::text
  FROM pg_collation o JOIN pg_namespace n ON n.oid = o.collnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_collation'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'operator', o.oprname::text
  FROM pg_operator o JOIN pg_namespace n ON n.oid = o.oprnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_operator'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'operator class', o.opcname::text
  FROM pg_opclass o JOIN pg_namespace n ON n.oid = o.opcnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_opclass'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'operator family', o.opfname::text
  FROM pg_opfamily o JOIN pg_namespace n ON n.oid = o.opfnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_opfamily'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'text search configuration', o.cfgname::text
  FROM pg_ts_config o JOIN pg_namespace n ON n.oid = o.cfgnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_config'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'text search dictionary', o.dictname::text
  FROM pg_ts_dict o JOIN pg_namespace n ON n.oid = o.dictnamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_dict'::regclass AND x.objid = o.oid AND x.deptype = 'e')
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
  SELECT 'conversion', o.conname::text
  FROM pg_conversion o JOIN pg_namespace n ON n.oid = o.connamespace
  WHERE n.nspname = $1 AND NOT EXISTS (
    SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_conversion'::regclass AND x.objid = o.oid AND x.deptype = 'e')
  UNION ALL
  SELECT 'policy', c.relname || '.' || pol.polname
  FROM pg_policy pol JOIN pg_class c ON c.oid = pol.polrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1
  UNION ALL
  SELECT 'rule', c.relname || '.' || rw.rulename
  FROM pg_rewrite rw JOIN pg_class c ON c.oid = rw.ev_class JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = $1 AND rw.rulename <> '_RETURN'
  UNION ALL
  SELECT k.kind, c.relname::text
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace,
  LATERAL (VALUES
    ('row-level security', c.relrowsecurity OR c.relforcerowsecurity),
    ('table inheritance', EXISTS (SELECT 1 FROM pg_inherits i WHERE i.inhrelid = c.oid OR i.inhparent = c.oid))
  ) AS k(kind, found)
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'r' AND k.found
  UNION ALL
  SELECT k.kind, c.relname || '.' || a.attname
  FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
  JOIN pg_type t ON t.oid = a.atttypid,
  LATERAL (VALUES
    ('column storage', a.attstorage <> t.typstorage),
    ('column compression', a.attcompression <> ''),
    ('column statistics target', a.attstattarget IS NOT NULL),
    ('column options', a.attoptions IS NOT NULL)
  ) AS k(kind, found)
  WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind = 'm' AND a.attnum > 0 AND NOT a.attisdropped AND k.found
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

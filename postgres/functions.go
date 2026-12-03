// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectFunctions reads the functions and procedures of the schema s.Name into s, with what
// they read and call, what calls them, and what Restore needs. The members of an extension, and
// the functions PostgreSQL creates with a type (the constructors of a range type), are left out;
// a window function is refused. An aggregate is read as a function (see inspectAggregates).
func inspectFunctions(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT p.proname, oidvectortypes(p.proargtypes), p.prokind::text, quote_ident(n.nspname),
       CASE WHEN p.prokind IN ('f', 'p') THEN pg_get_functiondef(p.oid) ELSE '' END,
       COALESCE(pg_get_function_result(p.oid), ''), pg_get_function_arguments(p.oid)
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype IN ('e', 'i'))
ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		f := &schemycro.Function{}
		var kind, qualifier string
		if err := rows.Scan(&f.Name, &f.Args, &kind, &qualifier, &f.Def, &f.Returns, &f.Params); err != nil {
			return err
		}
		if kind == "w" {
			return &schemycro.UnsupportedError{Kind: "window function", Name: f.Signature()}
		}
		f.Procedure = kind == "p"
		// pg_get_functiondef qualifies the name whatever the search path.
		f.Def = strings.Replace(strings.TrimSpace(f.Def), " "+qualifier+".", " ", 1)
		s.Functions = append(s.Functions, f)
		return nil
	})
	if err != nil {
		return err
	}
	if err := inspectAggregates(ctx, q, s); err != nil {
		return err
	}

	// What a function reads.
	err = scan(ctx, q, `
SELECT DISTINCT p.proname || '(' || oidvectortypes(p.proargtypes) || ')', r.relname, COALESCE(a.attname, '')
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
JOIN pg_depend d ON d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.refclassid = 'pg_class'::regclass
JOIN pg_class r ON r.oid = d.refobjid AND r.relnamespace = n.oid
LEFT JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
WHERE n.nspname = $1 ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		var signature string
		var u schemycro.Use
		if err := rows.Scan(&signature, &u.Relation, &u.Column); err != nil {
			return err
		}
		if f := s.Function(signature); f != nil {
			f.Uses = append(f.Uses, u)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// What calls a function, or uses an operator, an operator class, a text search object, a
	// sequence or a type, of the schema: a column of the domain or type, an index or a constraint on such a
	// column, a domain, a type, a range type, a default
	// or generation expression, a constraint, an index, a statistics object, a policy, a rule, a
	// view, or a function.
	err = scan(ctx, q, `
WITH f AS (
  SELECT 'pg_proc'::regclass AS classid, p.oid, p.proname || '(' || oidvectortypes(p.proargtypes) || ')' AS signature
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = $1
  UNION ALL
  SELECT 'pg_operator'::regclass, o.oid, 'operator ' || o.oprname || '(' ||
    COALESCE(format_type(NULLIF(o.oprleft, 0), NULL), 'NONE') || ', ' || format_type(o.oprright, NULL) || ')'
  FROM pg_operator o JOIN pg_namespace n ON n.oid = o.oprnamespace WHERE n.nspname = $1
  UNION ALL
  SELECT 'pg_opclass'::regclass, c.oid, 'operator class ' || c.opcname || ' USING ' || a.amname || '()'
  FROM pg_opclass c JOIN pg_am a ON a.oid = c.opcmethod JOIN pg_namespace n ON n.oid = c.opcnamespace
  WHERE n.nspname = $1
  UNION ALL
  SELECT 'pg_type'::regclass, t.oid, 'domain ' || t.typname || '()'
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = $1 AND t.typtype = 'd'
  UNION ALL
  SELECT 'pg_type'::regclass, a.oid, 'domain ' || t.typname || '()'
  FROM pg_type a JOIN pg_type t ON t.oid = a.typelem JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE n.nspname = $1 AND t.typtype = 'd' AND t.typarray = a.oid
  UNION ALL
  SELECT 'pg_type'::regclass, t.oid, 'type ' || t.typname || '()'
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = $1 AND t.typtype = 'c'
    AND EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind = 'c')
  UNION ALL
  SELECT 'pg_type'::regclass, a.oid, 'type ' || t.typname || '()'
  FROM pg_type a JOIN pg_type t ON t.oid = a.typelem JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE n.nspname = $1 AND t.typtype = 'c' AND t.typarray = a.oid
    AND EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind = 'c')
  UNION ALL
  SELECT 'pg_type'::regclass, x.oid, 'range ' || t.typname || '()'
  FROM pg_range r JOIN pg_type t ON t.oid = r.rngtypid JOIN pg_namespace n ON n.oid = t.typnamespace
  JOIN pg_type m ON m.oid = r.rngmultitypid
  JOIN pg_type x ON x.oid IN (t.oid, t.typarray, m.oid, m.typarray)
  WHERE n.nspname = $1
  UNION ALL
  SELECT 'pg_class'::regclass, c.oid, 'sequence ' || c.relname || '()'
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = $1 AND c.relkind = 'S'
  UNION ALL
  SELECT 'pg_ts_config'::regclass, c.oid, 'text search configuration ' || c.cfgname || '()'
  FROM pg_ts_config c JOIN pg_namespace n ON n.oid = c.cfgnamespace WHERE n.nspname = $1
  UNION ALL
  SELECT 'pg_ts_dict'::regclass, d.oid, 'text search dictionary ' || d.dictname || '()'
  FROM pg_ts_dict d JOIN pg_namespace n ON n.oid = d.dictnamespace WHERE n.nspname = $1),
d AS (
  SELECT DISTINCT d.classid, d.objid, d.objsubid, f.signature FROM pg_depend d
  JOIN f ON f.oid = d.refobjid AND f.classid = d.refclassid
  WHERE d.deptype = 'n')
SELECT 'column', c.relname, a.attname, d.signature
FROM d JOIN pg_attrdef ad ON d.classid = 'pg_attrdef'::regclass AND ad.oid = d.objid
JOIN pg_class c ON c.oid = ad.adrelid JOIN pg_attribute a ON a.attrelid = ad.adrelid AND a.attnum = ad.adnum
UNION ALL
SELECT 'column', c.relname, a.attname, d.signature
FROM d JOIN pg_class c ON d.classid = 'pg_class'::regclass AND c.oid = d.objid AND c.relkind = 'r' AND d.objsubid > 0
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = d.objsubid
UNION ALL
SELECT 'type', c.relname, '', d.signature
FROM d JOIN pg_class c ON d.classid = 'pg_class'::regclass AND c.oid = d.objid AND c.relkind = 'c' AND d.objsubid > 0
UNION ALL
SELECT 'range', t.typname, '', d.signature
FROM d JOIN pg_type t ON d.classid = 'pg_type'::regclass AND t.oid = d.objid AND t.typtype = 'r'
UNION ALL
SELECT 'domain', t.typname, '', d.signature
FROM d JOIN pg_type t ON d.classid = 'pg_type'::regclass AND t.oid = d.objid AND t.typtype = 'd'
UNION ALL
SELECT 'domain', t.typname, '', d.signature
FROM d JOIN pg_constraint con ON d.classid = 'pg_constraint'::regclass AND con.oid = d.objid
JOIN pg_type t ON t.oid = con.contypid
UNION ALL
SELECT 'constraint', c.relname, con.conname, d.signature
FROM d JOIN pg_constraint con ON d.classid = 'pg_constraint'::regclass AND con.oid = d.objid
JOIN pg_class c ON c.oid = con.conrelid
UNION ALL
SELECT 'index', t.relname, i.relname, d.signature
FROM d JOIN pg_class i ON d.classid = 'pg_class'::regclass AND i.oid = d.objid AND i.relkind = 'i'
JOIN pg_index x ON x.indexrelid = i.oid JOIN pg_class t ON t.oid = x.indrelid
UNION ALL
SELECT 'index', t.relname, i.relname, f.signature
FROM pg_index x JOIN pg_class i ON i.oid = x.indexrelid JOIN pg_class t ON t.oid = x.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_attribute a ON a.attrelid = x.indrelid AND a.attnum = ANY (x.indkey)
JOIN f ON f.classid = 'pg_type'::regclass AND f.oid = a.atttypid
WHERE n.nspname = $1
UNION ALL
SELECT 'constraint', c.relname, con.conname, f.signature
FROM pg_constraint con JOIN pg_class c ON c.oid = con.conrelid JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = ANY (con.conkey)
JOIN f ON f.classid = 'pg_type'::regclass AND f.oid = a.atttypid
WHERE n.nspname = $1 AND con.contype <> 'f'
UNION ALL
SELECT 'statistics', c.relname, x.stxname, d.signature
FROM d JOIN pg_statistic_ext x ON d.classid = 'pg_statistic_ext'::regclass AND x.oid = d.objid
JOIN pg_class c ON c.oid = x.stxrelid
UNION ALL
SELECT 'policy', c.relname, pol.polname, d.signature
FROM d JOIN pg_policy pol ON d.classid = 'pg_policy'::regclass AND pol.oid = d.objid
JOIN pg_class c ON c.oid = pol.polrelid
UNION ALL
SELECT CASE rw.rulename WHEN '_RETURN' THEN 'view' ELSE 'rule' END, v.relname,
  CASE rw.rulename WHEN '_RETURN' THEN '' ELSE rw.rulename END, d.signature
FROM d JOIN pg_rewrite rw ON d.classid = 'pg_rewrite'::regclass AND rw.oid = d.objid
JOIN pg_class v ON v.oid = rw.ev_class
UNION ALL
SELECT 'function', p.proname || '(' || oidvectortypes(p.proargtypes) || ')', '', d.signature
FROM d JOIN pg_proc p ON d.classid = 'pg_proc'::regclass AND p.oid = d.objid
ORDER BY 1, 2, 3, 4`, s.Name, func(rows *sql.Rows) error {
		var kind, owner, object, signature string
		if err := rows.Scan(&kind, &owner, &object, &signature); err != nil {
			return err
		}
		switch kind {
		case "column":
			if t := s.Table(owner); t != nil {
				if c := t.Column(object); c != nil && !slices.Contains(c.Functions, signature) {
					c.Functions = append(c.Functions, signature)
				}
			}
		case "constraint":
			if t := s.Table(owner); t != nil {
				for _, k := range t.Constraints {
					if k.Name == object && !slices.Contains(k.Functions, signature) {
						k.Functions = append(k.Functions, signature)
					}
				}
			}
		case "rule":
			if r := findRule(rulesOf(s, owner), object); r != nil {
				r.Functions = append(r.Functions, signature)
			}
		case "type":
			for _, t := range s.Types {
				if t.Name == owner && !slices.Contains(t.Functions, signature) {
					t.Functions = append(t.Functions, signature)
				}
			}
		case "range":
			for _, r := range s.Ranges {
				if r.Name == owner && !slices.Contains(r.Functions, signature) {
					r.Functions = append(r.Functions, signature)
				}
			}
		case "domain":
			for _, dm := range s.Domains {
				if dm.Name == owner && !slices.Contains(dm.Functions, signature) {
					dm.Functions = append(dm.Functions, signature)
				}
			}
		case "policy":
			if t := s.Table(owner); t != nil {
				if pol := findPolicy(t.Policies, object); pol != nil {
					pol.Functions = append(pol.Functions, signature)
				}
			}
		case "statistics":
			if t := s.Table(owner); t != nil {
				if st := findStatistics(t.Statistics, object); st != nil {
					st.Functions = append(st.Functions, signature)
				}
			}
		case "index":
			var i *schemycro.Index
			if t := s.Table(owner); t != nil {
				i = t.Index(object)
			} else if m := s.MaterializedView(owner); m != nil {
				i = m.Index(object)
			}
			if i != nil && !slices.Contains(i.Functions, signature) {
				i.Functions = append(i.Functions, signature)
			}
		case "view":
			if v := s.View(owner); v != nil {
				v.Functions = append(v.Functions, signature)
			} else if m := s.MaterializedView(owner); m != nil {
				m.Functions = append(m.Functions, signature)
			}
		case "function":
			if f := s.Function(owner); f != nil && owner != signature {
				f.Functions = append(f.Functions, signature)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	// The owner and the comment, quoted by PostgreSQL.
	err = scan(ctx, q, `
SELECT p.proname || '(' || oidvectortypes(p.proargtypes) || ')',
       quote_ident(p.proname) || '(' || oidvectortypes(p.proargtypes) || ')',
       quote_ident(pg_get_userbyid(p.proowner)), p.proacl IS NOT NULL,
       COALESCE(quote_literal(obj_description(p.oid, 'pg_proc')), '')
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		var signature, routine, owner, comment string
		var acl bool
		if err := rows.Scan(&signature, &routine, &owner, &acl, &comment); err != nil {
			return err
		}
		f := s.Function(signature)
		if f == nil {
			return nil
		}
		f.Restore = append(f.Restore, "ALTER ROUTINE "+routine+" OWNER TO "+owner)
		if acl {
			// The function had privileges other than the default ones: they replace those.
			f.Restore = append(f.Restore, "REVOKE ALL ON ROUTINE "+routine+" FROM PUBLIC, "+owner)
		}
		if comment != "" {
			f.Restore = append(f.Restore, "COMMENT ON ROUTINE "+routine+" IS "+comment)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// The privileges, as granted by the owner.
	return scan(ctx, q, `
SELECT p.proname || '(' || oidvectortypes(p.proargtypes) || ')',
       quote_ident(p.proname) || '(' || oidvectortypes(p.proargtypes) || ')',
       CASE WHEN e.grantee = 0 THEN 'PUBLIC' ELSE quote_ident(pg_get_userbyid(e.grantee)) END,
       e.privilege_type, e.is_grantable
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace, aclexplode(p.proacl) e
WHERE n.nspname = $1 ORDER BY 1, 3, 4`, s.Name, func(rows *sql.Rows) error {
		var signature, routine, grantee, privilege string
		var grantable bool
		if err := rows.Scan(&signature, &routine, &grantee, &privilege, &grantable); err != nil {
			return err
		}
		f := s.Function(signature)
		if f == nil {
			return nil
		}
		stmt := "GRANT " + privilege + " ON ROUTINE " + routine + " TO " + grantee
		if grantable {
			stmt += " WITH GRANT OPTION"
		}
		// After the owner and the revocation, before the comment.
		i := len(f.Restore)
		if i > 0 && strings.HasPrefix(f.Restore[i-1], "COMMENT ON ROUTINE ") {
			i--
		}
		f.Restore = slices.Insert(f.Restore, i, stmt)
		return nil
	})
}

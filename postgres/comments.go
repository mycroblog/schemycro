// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// commentable is an object of a schema that can carry a comment: its key, as Change.Object
// names it for ChangeComment; its target, as COMMENT ON takes it; its comment; and the
// statements that drop it, or that drop what it belongs to, and the ALTER TABLE actions that do
// (see altered), which take its comment and its privileges away. One that can have privileges
// also has those (see privileges).
type commentable struct {
	key, target string
	comment     *string
	drops       []string
	alters      [][2]string
	granted
}

// granted is what an object that can have privileges needs to change them: the object as GRANT
// takes it, and its column for a column; its privileges, its default ones and its owner; and
// whether it keeps its owner when the plan creates it again, as views and functions do.
type granted struct {
	grant, column        string
	privileges, defaults *[]string
	owner                *string
	restored             bool
}

// commentables lists the objects of s that can carry a comment. drops gives the statements
// that drop the objects that stand in for functions (see withStandIns), by signature.
func commentables(s *schemycro.Schema, drops map[string]string) []commentable {
	var out []commentable
	add := func(key, target string, comment *string, drops ...string) {
		out = append(out, commentable{key: key, target: target, comment: comment, drops: drops})
	}
	// grants gives the object added last what changing its privileges needs.
	grants := func(g granted) { out[len(out)-1].granted = g }
	// altering adds an object that the ALTER TABLE action of the table drops.
	altering := func(key, target string, comment *string, alter, action string) {
		out = append(out, commentable{key: key, target: target, comment: comment, alters: [][2]string{{alter, action}}})
	}
	for _, t := range s.Tables {
		table := quoteIdent(t.Name)
		alter := "ALTER TABLE " + table
		add("table "+t.Name, "TABLE "+table, &t.Comment)
		grants(granted{grant: "TABLE " + table, privileges: &t.Privileges, defaults: &t.DefaultPrivileges, owner: &t.Owner})
		for _, c := range t.Columns {
			altering("column "+t.Name+"."+c.Name, "COLUMN "+table+"."+quoteIdent(c.Name), &c.Comment,
				alter, "DROP COLUMN "+quoteIdent(c.Name))
			// A column added again belongs to the same table, and so to its owner.
			grants(granted{grant: "TABLE " + table, column: quoteIdent(c.Name), privileges: &c.Privileges, owner: &t.Owner,
				restored: true})
		}
		for _, k := range t.Constraints {
			altering("constraint "+t.Name+"."+k.Name, "CONSTRAINT "+quoteIdent(k.Name)+" ON "+table, &k.Comment,
				alter, "DROP CONSTRAINT "+quoteIdent(k.Name))
		}
		for _, i := range t.Indexes {
			add("index "+i.Name, "INDEX "+quoteIdent(i.Name), &i.Comment, "DROP INDEX "+quoteIdent(i.Name))
		}
		for _, tg := range t.Triggers {
			add("trigger "+t.Name+"."+tg.Name, "TRIGGER "+quoteIdent(tg.Name)+" ON "+table, &tg.Comment,
				"DROP TRIGGER "+quoteIdent(tg.Name)+" ON "+table)
		}
		for _, p := range t.Policies {
			add("policy "+t.Name+"."+p.Name, "POLICY "+quoteIdent(p.Name)+" ON "+table, &p.Comment,
				"DROP POLICY "+quoteIdent(p.Name)+" ON "+table)
		}
		for _, r := range t.Rules {
			add("rule "+t.Name+"."+r.Name, "RULE "+quoteIdent(r.Name)+" ON "+table, &r.Comment,
				"DROP RULE "+quoteIdent(r.Name)+" ON "+table)
		}
		for _, st := range t.Statistics {
			add("statistics "+st.Name, "STATISTICS "+quoteIdent(st.Name), &st.Comment, "DROP STATISTICS "+quoteIdent(st.Name))
		}
	}
	view := func(kind string, v *schemycro.View) string {
		name := quoteIdent(v.Name)
		drop := "DROP " + strings.ToUpper(kind) + " " + name
		add(kind+" "+v.Name, strings.ToUpper(kind)+" "+name, &v.Comment, drop)
		grants(granted{grant: "TABLE " + name, privileges: &v.Privileges, defaults: &v.DefaultPrivileges, owner: &v.Owner,
			restored: true})
		for _, c := range v.Columns {
			add("column "+v.Name+"."+c.Name, "COLUMN "+name+"."+quoteIdent(c.Name), &c.Comment, drop)
			grants(granted{grant: "TABLE " + name, column: quoteIdent(c.Name), privileges: &c.Privileges,
				owner: &v.Owner, restored: true})
		}
		for _, tg := range v.Triggers {
			add("trigger "+v.Name+"."+tg.Name, "TRIGGER "+quoteIdent(tg.Name)+" ON "+name, &tg.Comment,
				"DROP TRIGGER "+quoteIdent(tg.Name)+" ON "+name)
		}
		for _, r := range v.Rules {
			add("rule "+v.Name+"."+r.Name, "RULE "+quoteIdent(r.Name)+" ON "+name, &r.Comment,
				"DROP RULE "+quoteIdent(r.Name)+" ON "+name)
		}
		return drop
	}
	for _, v := range s.Views {
		view("view", v)
	}
	for _, m := range s.MaterializedViews {
		drop := view("materialized view", &m.View)
		for _, i := range m.Indexes {
			add("index "+i.Name, "INDEX "+quoteIdent(i.Name), &i.Comment, drop, "DROP INDEX "+quoteIdent(i.Name))
		}
	}
	for _, f := range s.Functions {
		routine := quoteIdent(f.Name) + "(" + f.Args + ")"
		add(f.Signature(), "ROUTINE "+routine, &f.Comment, "DROP ROUTINE "+routine)
		grants(granted{grant: "ROUTINE " + routine, privileges: &f.Privileges, defaults: &f.DefaultPrivileges, owner: &f.Owner,
			restored: true})
	}
	for _, c := range s.Collations {
		// A collation that changes is renamed, and created again.
		add("collation "+c.Name, "COLLATION "+quoteIdent(c.Name), &c.Comment,
			"ALTER COLLATION "+quoteIdent(c.Name)+" RENAME TO "+quoteIdent(temporaryName(c.Name)))
	}
	standIn := func(sig, target string, comment *string) { add(sig, target, comment, drops[sig]) }
	for _, o := range s.Operators {
		standIn(o.Signature(), "OPERATOR "+o.Name+"("+o.Left+", "+o.Right+")", &o.Comment)
	}
	for _, c := range s.OperatorClasses {
		standIn(c.Signature(), "OPERATOR CLASS "+quoteIdent(c.Name)+" USING "+c.Method, &c.Comment)
	}
	for _, f := range s.OperatorFamilies {
		standIn(f.Signature(), "OPERATOR FAMILY "+quoteIdent(f.Name)+" USING "+f.Method, &f.Comment)
	}
	for _, d := range s.TextSearchDictionaries {
		standIn(d.Signature(), "TEXT SEARCH DICTIONARY "+quoteIdent(d.Name), &d.Comment)
	}
	for _, c := range s.TextSearchConfigurations {
		standIn(c.Signature(), "TEXT SEARCH CONFIGURATION "+quoteIdent(c.Name), &c.Comment)
	}
	for _, c := range s.Conversions {
		standIn(c.Signature(), "CONVERSION "+quoteIdent(c.Name), &c.Comment)
	}
	for _, d := range s.Domains {
		name := quoteIdent(d.Name)
		standIn(d.Signature(), "DOMAIN "+name, &d.Comment)
		grants(granted{grant: "DOMAIN " + name, privileges: &d.Privileges, defaults: &d.DefaultPrivileges, owner: &d.Owner})
		for _, k := range d.Checks {
			add("constraint "+d.Name+"."+k.Name, "CONSTRAINT "+quoteIdent(k.Name)+" ON DOMAIN "+name, &k.Comment,
				drops[d.Signature()], "ALTER DOMAIN "+name+" DROP CONSTRAINT "+quoteIdent(k.Name))
		}
	}
	for _, t := range s.Types {
		name := quoteIdent(t.Name)
		standIn(t.Signature(), "TYPE "+name, &t.Comment)
		grants(granted{grant: "TYPE " + name, privileges: &t.Privileges, defaults: &t.DefaultPrivileges, owner: &t.Owner})
		for _, a := range t.Attributes {
			add("column "+t.Name+"."+a.Name, "COLUMN "+name+"."+quoteIdent(a.Name), &a.Comment, drops[t.Signature()])
		}
	}
	for _, r := range s.Ranges {
		standIn(r.Signature(), "TYPE "+quoteIdent(r.Name), &r.Comment)
		grants(granted{grant: "TYPE " + quoteIdent(r.Name), privileges: &r.Privileges, defaults: &r.DefaultPrivileges,
			owner: &r.Owner})
		if f := r.Canonical; f != nil {
			// It goes and comes with its range type.
			routine := quoteIdent(f.Name) + "(" + f.Args + ")"
			add(f.Signature(), "ROUTINE "+routine, &f.Comment, drops[r.Signature()])
			grants(granted{grant: "ROUTINE " + routine, privileges: &f.Privileges, defaults: &f.DefaultPrivileges,
				owner: &f.Owner})
		}
	}
	for _, e := range s.Enums {
		standIn(e.Signature(), "TYPE "+quoteIdent(e.Name), &e.Comment)
		grants(granted{grant: "TYPE " + quoteIdent(e.Name), privileges: &e.Privileges, defaults: &e.DefaultPrivileges,
			owner: &e.Owner})
	}
	for _, b := range s.BaseTypes {
		standIn(b.Signature(), "TYPE "+quoteIdent(b.Name), &b.Comment)
		grants(granted{grant: "TYPE " + quoteIdent(b.Name), privileges: &b.Privileges, defaults: &b.DefaultPrivileges,
			owner: &b.Owner})
		for _, f := range b.Support {
			// It goes and comes with its type.
			routine := quoteIdent(f.Name) + "(" + f.Args + ")"
			add(f.Signature(), "ROUTINE "+routine, &f.Comment, drops[b.Signature()])
			grants(granted{grant: "ROUTINE " + routine, privileges: &f.Privileges, defaults: &f.DefaultPrivileges,
				owner: &f.Owner})
		}
	}
	for _, q := range s.Sequences {
		standIn(q.Signature(), "SEQUENCE "+quoteIdent(q.Name), &q.Comment)
		grants(granted{grant: "SEQUENCE " + quoteIdent(q.Name), privileges: &q.Privileges, defaults: &q.DefaultPrivileges,
			owner: &q.Owner})
	}
	return out
}

// inspectComments reads the comments of the objects of s.
func inspectComments(ctx context.Context, q querier, s *schemycro.Schema) error {
	byKey := map[string]*string{}
	for _, c := range commentables(s, nil) {
		byKey[c.key] = c.comment
	}
	return scan(ctx, q, `
WITH ns AS (SELECT oid FROM pg_namespace WHERE nspname = $1)
SELECT k.key, d.description FROM pg_description d JOIN (
  SELECT 'pg_class'::regclass AS classoid, c.oid, 0 AS objsubid,
         CASE c.relkind WHEN 'r' THEN 'table ' WHEN 'p' THEN 'table ' WHEN 'v' THEN 'view ' WHEN 'm' THEN 'materialized view '
           WHEN 'i' THEN 'index ' WHEN 'I' THEN 'index ' WHEN 'S' THEN 'sequence ' END || c.relname ||
         CASE c.relkind WHEN 'S' THEN '()' ELSE '' END AS key
  FROM pg_class c WHERE c.relnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_class'::regclass, c.oid, a.attnum, 'column ' || c.relname || '.' || a.attname
  FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
  WHERE c.relnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_constraint'::regclass, k.oid, 0, 'constraint ' || COALESCE(r.relname, t.typname) || '.' || k.conname
  FROM pg_constraint k LEFT JOIN pg_class r ON r.oid = k.conrelid LEFT JOIN pg_type t ON t.oid = k.contypid
  WHERE k.connamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_proc'::regclass, p.oid, 0, p.proname || '(' || oidvectortypes(p.proargtypes) || ')'
  FROM pg_proc p WHERE p.pronamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_trigger'::regclass, g.oid, 0, 'trigger ' || c.relname || '.' || g.tgname
  FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid WHERE c.relnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_policy'::regclass, p.oid, 0, 'policy ' || c.relname || '.' || p.polname
  FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid WHERE c.relnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_rewrite'::regclass, r.oid, 0, 'rule ' || c.relname || '.' || r.rulename
  FROM pg_rewrite r JOIN pg_class c ON c.oid = r.ev_class WHERE c.relnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_statistic_ext'::regclass, x.oid, 0, 'statistics ' || x.stxname
  FROM pg_statistic_ext x WHERE x.stxnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_collation'::regclass, c.oid, 0, 'collation ' || c.collname
  FROM pg_collation c WHERE c.collnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_operator'::regclass, o.oid, 0, 'operator ' || o.oprname || '(' ||
    COALESCE(format_type(NULLIF(o.oprleft, 0), NULL), 'NONE') || ', ' || format_type(o.oprright, NULL) || ')'
  FROM pg_operator o WHERE o.oprnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_opclass'::regclass, c.oid, 0, 'operator class ' || c.opcname || ' USING ' || a.amname || '()'
  FROM pg_opclass c JOIN pg_am a ON a.oid = c.opcmethod WHERE c.opcnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_opfamily'::regclass, f.oid, 0, 'operator family ' || f.opfname || ' USING ' || a.amname || '()'
  FROM pg_opfamily f JOIN pg_am a ON a.oid = f.opfmethod WHERE f.opfnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_ts_dict'::regclass, d.oid, 0, 'text search dictionary ' || d.dictname || '()'
  FROM pg_ts_dict d WHERE d.dictnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_ts_config'::regclass, c.oid, 0, 'text search configuration ' || c.cfgname || '()'
  FROM pg_ts_config c WHERE c.cfgnamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_conversion'::regclass, c.oid, 0, 'conversion ' || c.conname || '()'
  FROM pg_conversion c WHERE c.connamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT 'pg_type'::regclass, t.oid, 0,
    CASE t.typtype WHEN 'd' THEN 'domain ' WHEN 'c' THEN 'type ' WHEN 'e' THEN 'enum ' WHEN 'r' THEN 'range ' ELSE 'base type ' END || t.typname || '()'
  FROM pg_type t WHERE t.typnamespace IN (SELECT oid FROM ns) AND t.typtype IN ('d', 'c', 'r', 'e', 'b', 'p')
) k ON k.classoid = d.classoid AND k.oid = d.objoid AND k.objsubid = d.objsubid
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		var key, comment string
		if err := rows.Scan(&key, &comment); err != nil {
			return err
		}
		if c := byKey[key]; c != nil {
			*c = comment
		}
		return nil
	})
}

// altered reports whether one of stmts is an ALTER TABLE statement written by alterStmt whose
// head is alter and that has action among its actions.
func altered(stmts []string, alter, action string) bool {
	return slices.ContainsFunc(stmts, func(s string) bool {
		rest, ok := strings.CutPrefix(s, alter+"\n")
		return ok && slices.Contains(strings.Split(rest, ",\n"), "  "+action)
	})
}

// dropped reports whether stmts drop the object c, or what it belongs to.
func (c commentable) dropped(stmts []string) bool {
	return slices.ContainsFunc(c.drops, func(drop string) bool { return drop != "" && slices.Contains(stmts, drop) }) ||
		slices.ContainsFunc(c.alters, func(a [2]string) bool { return altered(stmts, a[0], a[1]) })
}

// comments returns the COMMENT ON statements that bring the comments of the objects of cur to
// those of des, given the statements before them: an object that comes, or that stmts drop and
// create again, gets its comment; one that stays gets its comment when it changes, and loses it.
func comments(cur, des *schemycro.Schema, drops map[string]string, stmts []string) []string {
	current := map[string]commentable{}
	for _, c := range commentables(cur, drops) {
		current[c.key] = c
	}
	var out []string
	for _, d := range commentables(des, drops) {
		c, ok := current[d.key]
		switch {
		case !ok || c.dropped(stmts):
			if *d.comment != "" {
				out = append(out, "COMMENT ON "+d.target+" IS "+quoteLiteral(*d.comment))
			}
		case *c.comment != *d.comment && *d.comment == "":
			out = append(out, "COMMENT ON "+d.target+" IS NULL")
		case *c.comment != *d.comment:
			out = append(out, "COMMENT ON "+d.target+" IS "+quoteLiteral(*d.comment))
		}
	}
	return out
}

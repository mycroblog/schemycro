// SPDX-License-Identifier: MIT

package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// signatures is the SQL expression that aggregates the signature (see Function.Signature) of
// the functions of pg_proc aliased p, one per line.
const signatures = `string_agg(DISTINCT p.proname || '(' || oidvectortypes(p.proargtypes) || ')', E'\n')`

// inspectOperators reads the operators, other than shells, the operator families and the
// operator classes the schema creates into s, with what they use. The members of a class are
// those that depend on it.
func inspectOperators(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT o.oprname, COALESCE(format_type(NULLIF(o.oprleft, 0), NULL), 'NONE'), format_type(o.oprright, NULL),
       o.oprcode::regproc::text,
       COALESCE((SELECT c.oprname FROM pg_operator c WHERE c.oid = o.oprcom), ''),
       COALESCE((SELECT c.oprname FROM pg_operator c WHERE c.oid = o.oprnegate), ''),
       CASE WHEN o.oprrest = 0 THEN '' ELSE o.oprrest::regproc::text END,
       CASE WHEN o.oprjoin = 0 THEN '' ELSE o.oprjoin::regproc::text END,
       o.oprcanhash, o.oprcanmerge,
       COALESCE((SELECT `+signatures+` FROM pg_proc p
                 WHERE p.oid IN (o.oprcode, o.oprrest, o.oprjoin) AND p.pronamespace = n.oid), '')
FROM pg_operator o JOIN pg_namespace n ON n.oid = o.oprnamespace
WHERE n.nspname = $1 AND o.oprcode <> 0 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_operator'::regclass AND x.objid = o.oid AND x.deptype = 'e')
ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		o := &schemycro.Operator{}
		var code, commutator, negator, restrict, join, fns string
		var hashes, merges bool
		if err := rows.Scan(&o.Name, &o.Left, &o.Right, &code, &commutator, &negator, &restrict, &join, &hashes, &merges, &fns); err != nil {
			return err
		}
		def := "CREATE OPERATOR " + o.Name + " (FUNCTION = " + code
		if o.Left != "NONE" {
			def += ", LEFTARG = " + o.Left
		}
		def += ", RIGHTARG = " + o.Right
		for _, a := range [][2]string{{"COMMUTATOR", commutator}, {"NEGATOR", negator}, {"RESTRICT", restrict}, {"JOIN", join}} {
			if a[1] != "" {
				def += ", " + a[0] + " = " + a[1]
			}
		}
		if hashes {
			def += ", HASHES"
		}
		if merges {
			def += ", MERGES"
		}
		o.Def, o.DependsOn = def+")", lines(fns)
		s.Operators = append(s.Operators, o)
		return nil
	})
	if err != nil {
		return err
	}
	err = scan(ctx, q, `
SELECT f.opfname, a.amname
FROM pg_opfamily f JOIN pg_am a ON a.oid = f.opfmethod JOIN pg_namespace n ON n.oid = f.opfnamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_opfamily'::regclass AND x.objid = f.oid AND x.deptype = 'e')
ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		f := &schemycro.OperatorFamily{}
		if err := rows.Scan(&f.Name, &f.Method); err != nil {
			return err
		}
		f.Def = "CREATE OPERATOR FAMILY " + quoteIdent(f.Name) + " USING " + f.Method
		s.OperatorFamilies = append(s.OperatorFamilies, f)
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
WITH m AS (
  SELECT d.refobjid AS class, 1 AS kind, ao.amopstrategy AS number,
         'OPERATOR ' || ao.amopstrategy || ' ' || op.oprname || '(' || format_type(ao.amoplefttype, NULL) || ', ' ||
           format_type(ao.amoprighttype, NULL) || ')' ||
           CASE ao.amoppurpose WHEN 'o' THEN ' FOR ORDER BY ' ||
             (SELECT quote_ident(sf.opfname) FROM pg_opfamily sf WHERE sf.oid = ao.amopsortfamily) ELSE '' END AS item,
         CASE WHEN op.oprnamespace = n.oid THEN 'operator ' || op.oprname || '(' ||
           COALESCE(format_type(NULLIF(op.oprleft, 0), NULL), 'NONE') || ', ' || format_type(op.oprright, NULL) || ')' END AS uses
  FROM pg_amop ao
  JOIN pg_depend d ON d.classid = 'pg_amop'::regclass AND d.objid = ao.oid AND d.refclassid = 'pg_opclass'::regclass
  JOIN pg_operator op ON op.oid = ao.amopopr
  JOIN pg_opclass c ON c.oid = d.refobjid JOIN pg_namespace n ON n.oid = c.opcnamespace
  WHERE n.nspname = $1
  UNION ALL
  SELECT d.refobjid, 2, ap.amprocnum,
         'FUNCTION ' || ap.amprocnum || ' (' || format_type(ap.amproclefttype, NULL) || ', ' ||
           format_type(ap.amprocrighttype, NULL) || ') ' || ap.amproc::regprocedure::text,
         CASE WHEN p.pronamespace = n.oid THEN p.proname || '(' || oidvectortypes(p.proargtypes) || ')' END
  FROM pg_amproc ap
  JOIN pg_depend d ON d.classid = 'pg_amproc'::regclass AND d.objid = ap.oid AND d.refclassid = 'pg_opclass'::regclass
  JOIN pg_proc p ON p.oid = ap.amproc
  JOIN pg_opclass c ON c.oid = d.refobjid JOIN pg_namespace n ON n.oid = c.opcnamespace
  WHERE n.nspname = $1)
SELECT c.opcname, a.amname, c.opcdefault, format_type(c.opcintype, NULL), f.opfname,
       f.opfnamespace = c.opcnamespace,
       CASE c.opckeytype WHEN 0 THEN '' ELSE format_type(c.opckeytype, NULL) END,
       COALESCE((SELECT string_agg(m.item, ', ' ORDER BY m.kind, m.number, m.item) FROM m WHERE m.class = c.oid), ''),
       COALESCE((SELECT string_agg(DISTINCT m.uses, E'\n') FROM m WHERE m.class = c.oid), '')
FROM pg_opclass c JOIN pg_am a ON a.oid = c.opcmethod JOIN pg_opfamily f ON f.oid = c.opcfamily
JOIN pg_namespace n ON n.oid = c.opcnamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_opclass'::regclass AND x.objid = c.oid AND x.deptype = 'e')
ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		c := &schemycro.OperatorClass{}
		var isDefault, ownFamily bool
		var typ, family, storage, items, uses string
		if err := rows.Scan(&c.Name, &c.Method, &isDefault, &typ, &family, &ownFamily, &storage, &items, &uses); err != nil {
			return err
		}
		def := "CREATE OPERATOR CLASS " + quoteIdent(c.Name)
		if isDefault {
			def += " DEFAULT"
		}
		def += " FOR TYPE " + typ + " USING " + c.Method + " FAMILY " + quoteIdent(family) + " AS " + items
		if storage != "" {
			def += ", STORAGE " + storage
		}
		c.Def, c.DependsOn = def, lines(uses)
		if ownFamily {
			f := &schemycro.OperatorFamily{Name: family, Method: c.Method}
			c.DependsOn = append(c.DependsOn, f.Signature())
		}
		slices.Sort(c.DependsOn)
		s.OperatorClasses = append(s.OperatorClasses, c)
		return nil
	})
}

// lines splits s into its lines, or returns nil if s is empty.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// standIns are what withStandIns adds for the planner, by signature: the statements that create
// each, and the one that drops it.
type standIns struct {
	create map[string][]string
	drop   map[string]string
	// kept holds, by signature, the definition of cur that an enum type that gains labels in
	// place keeps for the planner (see alterEnums).
	kept map[string]string
}

// withStandIns returns a copy of s whose functions include, for the planner, one function for
// each sequence, composite type, range type, enum type, base type, conversion, domain, operator, operator class and family, and text search dictionary and configuration
// of s,
// with its Signature and what it uses, so that the plan creates each after what it uses and
// before what uses it, and drops it in the reverse order. Its Returns is what CREATE OR REPLACE
// cannot change: all of an operator, class or family, and the base type and collation of a
// domain, which the plan drops and creates again with what uses it when they change; the template of a dictionary and the parser of a
// configuration, which the plan otherwise changes in place (see alterTextSearch). It adds the
// statements that create them to in, and those that drop them unless in has them: the planner
// calls it with the current schema first, then with the desired one.
func withStandIns(s *schemycro.Schema, in standIns) *schemycro.Schema {
	out := *s
	out.Functions = slices.Clone(s.Functions)
	// def is what the plan compares, fixed what CREATE OR REPLACE cannot change.
	add := func(sig, def, fixed string, create []string, drop string, fns []string) {
		name, args, _ := strings.Cut(strings.TrimSuffix(sig, ")"), "(")
		out.Functions = append(out.Functions, &schemycro.Function{Name: name, Args: args, Def: def, Returns: fixed, DependsOn: fns})
		in.create[sig] = create
		// The statement that drops an object is that of the first schema, which has it.
		if _, ok := in.drop[sig]; !ok {
			in.drop[sig] = drop
		}
	}
	for _, t := range s.Types {
		// Its attributes change in place (see alterTypes).
		add(t.Signature(), "type", "type", []string{t.Def}, "DROP TYPE "+quoteIdent(t.Name), t.DependsOn)
	}
	for _, q := range s.Sequences {
		// Its options change in place (see alterSequences), and its owner apart (see owners).
		add(q.Signature(), q.Def, "sequence", []string{q.Def}, "DROP SEQUENCE "+quoteIdent(q.Name), nil)
	}
	for _, r := range s.Ranges {
		if f := r.Canonical; f != nil {
			// The canonical function needs the type as a shell, and the type the function.
			def := f.Def + ";\n" + r.Def
			add(r.Signature(), def, def, []string{"CREATE TYPE " + quoteIdent(r.Name), f.Def, r.Def}, dropType(r.Name), r.DependsOn)
			continue
		}
		add(r.Signature(), r.Def, r.Def, []string{r.Def}, "DROP TYPE "+quoteIdent(r.Name), r.DependsOn)
	}
	for _, e := range s.Enums {
		// One that gains labels in place stands for its current definition: the plan adds them
		// apart (see alterEnums).
		def := cmp.Or(in.kept[e.Signature()], e.Def)
		add(e.Signature(), def, def, []string{e.Def}, "DROP TYPE "+quoteIdent(e.Name), nil)
	}
	for _, b := range s.BaseTypes {
		if len(b.Properties) == 0 {
			add(b.Signature(), b.Def, b.Def, []string{b.Def}, "DROP TYPE "+quoteIdent(b.Name), b.DependsOn)
			continue
		}
		// Its support functions need the type as a shell, and the type its support functions.
		// What ALTER TYPE can set is left out of what the plan compares (see alterBaseTypes).
		create := []string{"CREATE TYPE " + quoteIdent(b.Name)}
		for _, f := range b.Support {
			create = append(create, f.Def)
		}
		create = append(create, b.Def)
		add(b.Signature(), strings.Join(create[1:], ";\n"), fixedDef(b), create, dropType(b.Name), b.DependsOn)
	}
	for _, d := range s.Domains {
		// What ALTER DOMAIN changes is left out of what the plan compares (see alterDomains).
		fixed := domainDef(d, false)
		add(d.Signature(), fixed, fixed, []string{d.Def}, "DROP DOMAIN "+quoteIdent(d.Name), d.DependsOn)
	}
	for _, f := range s.OperatorFamilies {
		add(f.Signature(), f.Def, f.Def, []string{f.Def}, "DROP OPERATOR FAMILY "+quoteIdent(f.Name)+" USING "+f.Method, nil)
	}
	for _, o := range s.Operators {
		add(o.Signature(), o.Def, o.Def, []string{o.Def}, "DROP OPERATOR "+o.Name+"("+o.Left+", "+o.Right+")", o.DependsOn)
	}
	for _, c := range s.OperatorClasses {
		add(c.Signature(), c.Def, c.Def, []string{c.Def}, "DROP OPERATOR CLASS "+quoteIdent(c.Name)+" USING "+c.Method, c.DependsOn)
	}
	for _, d := range s.TextSearchDictionaries {
		add(d.Signature(), d.Def, "template "+d.Template, []string{d.Def}, "DROP TEXT SEARCH DICTIONARY "+quoteIdent(d.Name), nil)
	}
	for _, c := range s.Conversions {
		add(c.Signature(), c.Def, c.Def, []string{c.Def}, "DROP CONVERSION "+quoteIdent(c.Name), c.DependsOn)
	}
	for _, c := range s.TextSearchConfigurations {
		create := append([]string{c.Def}, c.Mappings...)
		add(c.Signature(), strings.Join(create, ";\n"), "parser "+c.Parser, create,
			"DROP TEXT SEARCH CONFIGURATION "+quoteIdent(c.Name), c.DependsOn)
	}
	return &out
}

// SPDX-License-Identifier: MIT

package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"

	"github.com/mycroblog/schemycro"
)

// baseTypeWhere selects, with the type t in the namespace n, the base types of a schema other than
// the array types PostgreSQL creates with types, and its shell types; not those of extensions.
const baseTypeWhere = `n.nspname = $1 AND (t.typtype = 'b' AND NOT EXISTS (SELECT 1 FROM pg_type e WHERE e.typarray = t.oid)
    OR t.typtype = 'p' AND NOT t.typisdefined) AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')`

// supportOf is the SQL condition that the function p is a support function of the type t: its
// input, output, receive or send function, which takes or returns it.
const supportOf = `p.oid IN (t.typinput, t.typoutput, t.typreceive, t.typsend)
    AND (p.prorettype = t.oid OR t.oid = ANY (p.proargtypes))`

// settable are the properties of a base type that ALTER TYPE ... SET changes without a function
// that takes or returns the type. STORAGE is not one: PostgreSQL does not change the storage of
// the columns of the type with it.
var settable = []string{"TYPMOD_IN", "TYPMOD_OUT", "ANALYZE", "SUBSCRIPT"}

// inspectBaseTypes reads the base types and shell types the schema creates into s, with their
// support functions.
func inspectBaseTypes(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT t.typname, t.typtype = 'p',
       t.typinput::regproc::text, t.typoutput::regproc::text,
       CASE t.typreceive WHEN 0 THEN '' ELSE t.typreceive::regproc::text END,
       CASE t.typsend WHEN 0 THEN '' ELSE t.typsend::regproc::text END,
       CASE t.typmodin WHEN 0 THEN '' ELSE t.typmodin::regproc::text END,
       CASE t.typmodout WHEN 0 THEN '' ELSE t.typmodout::regproc::text END,
       CASE t.typanalyze WHEN 0 THEN '' ELSE t.typanalyze::regproc::text END,
       CASE t.typsubscript WHEN 0 THEN '' ELSE t.typsubscript::regproc::text END,
       t.typlen, t.typbyval, t.typalign::text, t.typstorage::text, t.typcategory::text, t.typispreferred,
       t.typdefault, CASE t.typelem WHEN 0 THEN '' ELSE format_type(t.typelem, NULL) END, t.typdelim::text,
       t.typcollation <> 0
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
WHERE `+baseTypeWhere+`
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		b := &schemycro.BaseType{}
		var shell, byValue, preferred, collatable bool
		var input, output, receive, send, modIn, modOut, analyze, subscript, align, storage, category, elem, delim string
		var length int
		var def sql.NullString
		if err := rows.Scan(&b.Name, &shell, &input, &output, &receive, &send, &modIn, &modOut, &analyze, &subscript,
			&length, &byValue, &align, &storage, &category, &preferred, &def, &elem, &delim, &collatable); err != nil {
			return err
		}
		if !shell {
			prop := func(name, value string) {
				if value != "" {
					b.Properties = append(b.Properties, name+" = "+value)
				}
			}
			prop("INPUT", input)
			prop("OUTPUT", output)
			prop("RECEIVE", receive)
			prop("SEND", send)
			prop("TYPMOD_IN", modIn)
			prop("TYPMOD_OUT", modOut)
			prop("ANALYZE", analyze)
			prop("SUBSCRIPT", subscript)
			if length < 0 {
				prop("INTERNALLENGTH", "VARIABLE")
			} else {
				prop("INTERNALLENGTH", strconv.Itoa(length))
			}
			if byValue {
				b.Properties = append(b.Properties, "PASSEDBYVALUE")
			}
			prop("ALIGNMENT", map[string]string{"c": "char", "s": "int2", "i": "int4", "d": "double"}[align])
			prop("STORAGE", map[string]string{"p": "plain", "e": "external", "x": "extended", "m": "main"}[storage])
			prop("CATEGORY", quoteLiteral(category))
			prop("PREFERRED", strconv.FormatBool(preferred))
			if def.Valid {
				prop("DEFAULT", quoteLiteral(def.String))
			}
			prop("ELEMENT", elem)
			prop("DELIMITER", quoteLiteral(delim))
			prop("COLLATABLE", strconv.FormatBool(collatable))
		}
		b.Def = baseTypeDef(b.Name, b.Properties)
		s.BaseTypes = append(s.BaseTypes, b)
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT t.typname, p.proname, oidvectortypes(p.proargtypes), quote_ident(n.nspname), pg_get_functiondef(p.oid),
       pg_get_function_result(p.oid), pg_get_function_arguments(p.oid)
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace JOIN pg_proc p ON p.pronamespace = n.oid AND `+supportOf+`
WHERE `+baseTypeWhere+`
ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		var name, qualifier string
		f := &schemycro.Function{}
		if err := rows.Scan(&name, &f.Name, &f.Args, &qualifier, &f.Def, &f.Returns, &f.Params); err != nil {
			return err
		}
		// pg_get_functiondef qualifies the name whatever the search path.
		f.Def = strings.Replace(strings.TrimSpace(f.Def), " "+qualifier+".", " ", 1)
		for _, b := range s.BaseTypes {
			if b.Name == name {
				b.Support = append(b.Support, f)
			}
		}
		return nil
	})
}

// baseTypeDef writes the CREATE TYPE statement that creates the base type name with properties,
// or the shell type name when there are none.
func baseTypeDef(name string, properties []string) string {
	if len(properties) == 0 {
		return "CREATE TYPE " + quoteIdent(name)
	}
	return "CREATE TYPE " + quoteIdent(name) + " (" + strings.Join(properties, ", ") + ")"
}

// property returns the value of the property name of b, such as "plain" for STORAGE, or "".
func property(b *schemycro.BaseType, name string) string {
	for _, p := range b.Properties {
		if v, ok := strings.CutPrefix(p, name+" = "); ok {
			return v
		}
	}
	return ""
}

// fixedDef is what ALTER TYPE cannot change in the base type b: its support functions and its
// properties other than those it can set (see settable).
func fixedDef(b *schemycro.BaseType) string {
	var defs []string
	for _, f := range b.Support {
		defs = append(defs, f.Def)
	}
	var fixed []string
	for _, p := range b.Properties {
		name, _, _ := strings.Cut(p, " = ")
		if !slices.Contains(settable, name) {
			fixed = append(fixed, p)
		}
	}
	return strings.Join(append(defs, baseTypeDef(b.Name, fixed)), ";\n")
}

// alterBaseTypes returns, by signature, the ALTER TYPE statement that sets what ALTER TYPE can
// set (see settable) of each base type of cur to its value in des. The plan uses it for a type
// whose fixedDef stays.
func alterBaseTypes(cur, des *schemycro.Schema) map[string][]string {
	out := map[string][]string{}
	for _, c := range cur.BaseTypes {
		for _, d := range des.BaseTypes {
			if c.Name != d.Name {
				continue
			}
			var set []string
			for _, name := range settable {
				if v := property(d, name); v != property(c, name) {
					set = append(set, name+" = "+cmp.Or(v, "NONE"))
				}
			}
			out[d.Signature()] = []string{"ALTER TYPE " + quoteIdent(d.Name) + " SET (" + strings.Join(set, ", ") + ")"}
		}
	}
	return out
}

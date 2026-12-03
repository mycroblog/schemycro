// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"regexp"

	"github.com/mycroblog/schemycro"
)

// inspectCollations reads the collations the schema creates into s.
func inspectCollations(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT o.collname, o.collprovider::text, o.collisdeterministic,
       COALESCE(quote_literal(o.collcollate), ''), COALESCE(quote_literal(o.collctype), ''),
       COALESCE(quote_literal(o.colllocale), ''), COALESCE(quote_literal(o.collicurules), '')
FROM pg_collation o JOIN pg_namespace n ON n.oid = o.collnamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_collation'::regclass AND x.objid = o.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		var name, provider, collate, ctype, locale, rules string
		var deterministic bool
		if err := rows.Scan(&name, &provider, &deterministic, &collate, &ctype, &locale, &rules); err != nil {
			return err
		}
		def := "CREATE COLLATION " + quoteIdent(name) + " (provider = "
		switch provider {
		case "c":
			def += "libc, lc_collate = " + collate + ", lc_ctype = " + ctype
		case "i":
			def += "icu, locale = " + locale
		default:
			def += "builtin, locale = " + locale
		}
		if rules != "" {
			def += ", rules = " + rules
		}
		if !deterministic {
			def += ", deterministic = false"
		}
		s.Collations = append(s.Collations, &schemycro.Collation{Name: name, Def: def + ")"})
		return nil
	})
}

// collations returns the statements that run first: those that rename each collation that
// changes to its temporary name (see renamed), then those that create the new and changed
// collations; and those that run last: those that drop the collations that go and the renamed
// ones. DROP COLLATION fails if anything still uses a renamed collation, so that nothing keeps
// the old definition.
func collations(changes []schemycro.Change, des *schemycro.Schema, renamed map[string]string) (first, last []string) {
	for _, c := range changes {
		switch c.Kind {
		case schemycro.ChangeCollation:
			first = append(first, "ALTER COLLATION "+quoteIdent(c.Table)+" RENAME TO "+quoteIdent(renamed[c.Table]))
			last = append(last, "DROP COLLATION "+quoteIdent(renamed[c.Table]))
		case schemycro.DropCollation:
			last = append(last, "DROP COLLATION "+quoteIdent(c.Table))
		}
	}
	for _, d := range des.Collations {
		for _, c := range changes {
			if c.Table == d.Name && (c.Kind == schemycro.AddCollation || c.Kind == schemycro.ChangeCollation) {
				first = append(first, d.Def)
			}
		}
	}
	return first, last
}

// temporaryName is the name a collation that changes takes while the plan creates it again.
func temporaryName(collation string) string { return "schemycro_old_" + collation }

// renameCollations returns a copy of cur as it is once the collations that changes changes are
// renamed to their temporary names, with those names: the columns that use one, and the
// definitions that name one, name the temporary one. The plan made from the copy changes them to
// the new collation, and builds again the indexes, constraints and views that use it.
func renameCollations(cur *schemycro.Schema, changes []schemycro.Change) (*schemycro.Schema, map[string]string, error) {
	renamed := map[string]string{}
	var patterns []*regexp.Regexp
	var names []string
	for _, c := range changes {
		if c.Kind == schemycro.ChangeCollation {
			renamed[c.Table] = temporaryName(c.Table)
			// PostgreSQL writes the name bare when it can, quoted otherwise.
			patterns = append(patterns, regexp.MustCompile(`COLLATE (`+regexp.QuoteMeta(c.Table)+`|`+
				regexp.QuoteMeta(quoteIdent(c.Table))+`)([^A-Za-z0-9_$"]|$)`))
			names = append(names, c.Table)
		}
	}
	if len(renamed) == 0 {
		return cur, renamed, nil
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return nil, nil, err
	}
	out := &schemycro.Schema{}
	if err := json.Unmarshal(b, out); err != nil {
		return nil, nil, err
	}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Field(i)
				if v.Type().Field(i).Name == "Collation" && f.Kind() == reflect.String {
					if r, ok := renamed[f.String()]; ok {
						f.SetString(r)
					}
					continue
				}
				walk(f)
			}
		case reflect.String:
			s := v.String()
			for i, p := range patterns {
				s = p.ReplaceAllString(s, "COLLATE "+quoteIdent(renamed[names[i]])+"$2")
			}
			v.SetString(s)
		}
	}
	walk(reflect.ValueOf(out))
	out.Collations = cur.Collations
	return out, renamed, nil
}

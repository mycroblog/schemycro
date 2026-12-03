// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectDomains reads the domains the schema creates into s.
func inspectDomains(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT t.typname, format_type(t.typbasetype, t.typtypmod), t.typnotnull, COALESCE(t.typdefault, ''),
       CASE WHEN t.typcollation <> 0 AND t.typcollation <> b.typcollation THEN co.collname ELSE '' END,
       COALESCE((SELECT string_agg(con.conname || E'\t' || pg_get_constraintdef(con.oid), E'\n' ORDER BY con.conname)
                 FROM pg_constraint con WHERE con.contypid = t.oid AND con.contype = 'c'), '')
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace JOIN pg_type b ON b.oid = t.typbasetype
LEFT JOIN pg_collation co ON co.oid = t.typcollation
WHERE n.nspname = $1 AND t.typtype = 'd' AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		d := &schemycro.Domain{}
		var checks string
		if err := rows.Scan(&d.Name, &d.Type, &d.NotNull, &d.Default, &d.Collation, &checks); err != nil {
			return err
		}
		for _, c := range lines(checks) {
			name, def, _ := strings.Cut(c, "\t")
			d.Checks = append(d.Checks, &schemycro.Constraint{Name: name, Kind: schemycro.Check, Def: def})
		}
		d.Def = domainDef(d, true)
		s.Domains = append(s.Domains, d)
		return nil
	})
}

// domainDef writes the CREATE DOMAIN statement that creates d: all of it, or only its base type
// and collation, which ALTER DOMAIN cannot change.
func domainDef(d *schemycro.Domain, all bool) string {
	def := "CREATE DOMAIN " + quoteIdent(d.Name) + " AS " + d.Type
	if d.Collation != "" {
		def += " COLLATE " + quoteIdent(d.Collation)
	}
	if !all {
		return def
	}
	if d.Default != "" {
		def += " DEFAULT " + d.Default
	}
	if d.NotNull {
		def += " NOT NULL"
	}
	for _, k := range d.Checks {
		def += " CONSTRAINT " + quoteIdent(k.Name) + " " + k.Def
	}
	return def
}

// domainOf returns the domain of s that a column of type typ holds, as itself or as an array,
// and the type of the column with the domain's base type in its place; or nil.
func domainOf(s *schemycro.Schema, typ string) (*schemycro.Domain, string) {
	for _, d := range s.Domains {
		for _, name := range []string{d.Name, quoteIdent(d.Name)} {
			if rest, ok := strings.CutPrefix(typ, name); ok && (rest == "" || strings.HasPrefix(rest, "[")) {
				return d, d.Type + rest
			}
		}
	}
	return nil, ""
}

// alterDomains returns the ALTER DOMAIN statements that change in place the domains that the
// plan keeps: first those that drop defaults, NOT NULL and checks, then those that set and add
// them.
func (p *planner) alterDomains() (first, last []string) {
	for _, d := range p.des.Domains {
		var c *schemycro.Domain
		for _, cd := range p.cur.Domains {
			if cd.Name == d.Name {
				c = cd
			}
		}
		if c == nil || p.goneFns[d.Signature()] {
			continue
		}
		alter := "ALTER DOMAIN " + quoteIdent(d.Name) + " "
		switch {
		case d.Default == "" && c.Default != "":
			first = append(first, alter+"DROP DEFAULT")
		case d.Default != c.Default:
			last = append(last, alter+"SET DEFAULT "+d.Default)
		}
		switch {
		case c.NotNull && !d.NotNull:
			first = append(first, alter+"DROP NOT NULL")
		case d.NotNull && !c.NotNull:
			last = append(last, alter+"SET NOT NULL")
		}
		find := func(ks []*schemycro.Constraint, name string) *schemycro.Constraint {
			for _, k := range ks {
				if k.Name == name {
					return k
				}
			}
			return nil
		}
		for _, k := range c.Checks {
			if dk := find(d.Checks, k.Name); dk == nil || dk.Def != k.Def {
				first = append(first, alter+"DROP CONSTRAINT "+quoteIdent(k.Name))
			}
		}
		for _, k := range d.Checks {
			if ck := find(c.Checks, k.Name); ck == nil || ck.Def != k.Def {
				last = append(last, alter+"ADD CONSTRAINT "+quoteIdent(k.Name)+" "+k.Def)
			}
		}
	}
	return first, last
}

// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectEnums reads the enum types the schema creates into s, with their labels in order.
func inspectEnums(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT t.typname, e.enumlabel
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace LEFT JOIN pg_enum e ON e.enumtypid = t.oid
WHERE n.nspname = $1 AND t.typtype = 'e' AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
ORDER BY t.typname, e.enumsortorder`, s.Name, func(rows *sql.Rows) error {
		var name string
		var label sql.NullString
		if err := rows.Scan(&name, &label); err != nil {
			return err
		}
		if len(s.Enums) == 0 || s.Enums[len(s.Enums)-1].Name != name {
			s.Enums = append(s.Enums, &schemycro.EnumType{Name: name})
		}
		if label.Valid {
			e := s.Enums[len(s.Enums)-1]
			e.Labels = append(e.Labels, label.String)
		}
		return nil
	})
	for _, e := range s.Enums {
		e.Def = enumDef(e.Name, e.Labels)
	}
	return err
}

// enumDef writes the CREATE TYPE statement that creates the enum type name with labels.
func enumDef(name string, labels []string) string {
	quoted := make([]string, len(labels))
	for i, l := range labels {
		quoted[i] = quoteLiteral(l)
	}
	return "CREATE TYPE " + quoteIdent(name) + " AS ENUM (" + strings.Join(quoted, ", ") + ")"
}

// alterEnums returns, by signature, the ALTER TYPE statements that add to an enum type of cur
// the labels it gains in des, each in its place, when it keeps its other labels in their order.
// PostgreSQL refuses to use a label in the transaction that adds it, so an enum type is left out,
// for the plan to drop and create it again, when a label it gains is a literal of a definition
// of des (see addedLabelUsed), or when des casts values of another type to a type that holds it.
func alterEnums(cur, des *schemycro.Schema) map[string][]string {
	out := map[string][]string{}
	for _, d := range des.Enums {
		i := slices.IndexFunc(cur.Enums, func(c *schemycro.EnumType) bool { return c.Name == d.Name })
		if i < 0 {
			continue
		}
		c := cur.Enums[i]
		var kept, added []string
		for _, l := range d.Labels {
			if slices.Contains(c.Labels, l) {
				kept = append(kept, l)
			} else {
				added = append(added, l)
			}
		}
		if !slices.Equal(kept, c.Labels) || addedLabelUsed(added, des) || castsTo(cur, des, d) {
			continue
		}
		var stmts []string
		prev := ""
		for _, l := range d.Labels {
			if !slices.Contains(added, l) {
				prev = l
				continue
			}
			stmt := "ALTER TYPE " + quoteIdent(d.Name) + " ADD VALUE " + quoteLiteral(l)
			switch {
			case prev != "":
				stmt += " AFTER " + quoteLiteral(prev)
			case len(c.Labels) > 0:
				stmt += " BEFORE " + quoteLiteral(c.Labels[0])
			}
			stmts = append(stmts, stmt)
			prev = l
		}
		out[d.Signature()] = stmts
	}
	return out
}

// addedLabelUsed reports whether one of labels is, as a string literal, in a definition of s: a
// default, a generation expression, a constraint, an index, a statistics object, a policy, a
// rule, a trigger, a view, a materialized view, a function, or a domain. It may find a literal
// that is not a label of the type, which only makes the plan create the type again.
func addedLabelUsed(labels []string, s *schemycro.Schema) bool {
	var defs []string
	table := func(t *schemycro.Table) {
		for _, c := range t.Columns {
			defs = append(defs, c.Default, c.Generated)
		}
		for _, k := range t.Constraints {
			defs = append(defs, k.Def)
		}
		for _, i := range t.Indexes {
			defs = append(defs, i.Def)
		}
		for _, st := range t.Statistics {
			defs = append(defs, st.Def)
		}
		for _, p := range t.Policies {
			defs = append(defs, p.Def)
		}
		for _, r := range t.Rules {
			defs = append(defs, r.Def)
		}
		for _, tg := range t.Triggers {
			defs = append(defs, tg.Def)
		}
	}
	for _, t := range s.Tables {
		table(t)
	}
	for _, v := range s.Views {
		defs = append(defs, v.Def)
		table(&schemycro.Table{Rules: v.Rules, Triggers: v.Triggers})
	}
	for _, m := range s.MaterializedViews {
		defs = append(defs, m.Def)
		table(&schemycro.Table{Indexes: m.Indexes})
	}
	for _, f := range s.Functions {
		defs = append(defs, f.Def)
	}
	for _, d := range s.Domains {
		defs = append(defs, d.Def)
	}
	return slices.ContainsFunc(defs, func(def string) bool {
		return slices.ContainsFunc(labels, func(l string) bool { return strings.Contains(def, quoteLiteral(l)) })
	})
}

// castsTo reports whether the plan from cur to des casts values of another type to a type that
// holds e, an enum type of des, itself or through domains, composite types and range types: a
// column of a table that stays, an attribute of a composite type that stays, or a domain that
// stays, whose type changes.
func castsTo(cur, des *schemycro.Schema, e *schemycro.EnumType) bool {
	holds := map[string]bool{e.Signature(): true}
	in := func(fns []string) bool { return slices.ContainsFunc(fns, func(f string) bool { return holds[f] }) }
	for more := true; more; {
		more = false
		mark := func(sig string, fns []string) {
			if !holds[sig] && in(fns) {
				holds[sig], more = true, true
			}
		}
		for _, d := range des.Domains {
			mark(d.Signature(), d.Functions)
		}
		for _, t := range des.Types {
			mark(t.Signature(), t.Functions)
		}
		for _, r := range des.Ranges {
			mark(r.Signature(), r.Functions)
		}
	}
	for _, dt := range des.Tables {
		ct := cur.Table(dt.Name)
		if ct == nil {
			continue
		}
		for _, dc := range dt.Columns {
			if cc := ct.Column(dc.Name); cc != nil && cc.Type != dc.Type && in(dc.Functions) {
				return true
			}
		}
	}
	for _, d := range des.Types {
		c := typeNamed(cur, d.Name)
		if c == nil || !holds[d.Signature()] {
			continue
		}
		for _, a := range d.Attributes {
			if ca := (&schemycro.Table{Columns: c.Attributes}).Column(a.Name); ca != nil && ca.Type != a.Type {
				return true
			}
		}
	}
	for _, d := range des.Domains {
		if !holds[d.Signature()] {
			continue
		}
		for _, c := range cur.Domains {
			if c.Name == d.Name && c.Type != d.Type {
				return true
			}
		}
	}
	return false
}

// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectTypes reads the composite types the schema creates into s, with their attributes.
func inspectTypes(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
       CASE WHEN a.attcollation <> 0 AND a.attcollation <> at.typcollation THEN co.collname ELSE '' END
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_type t ON t.typrelid = c.oid
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
JOIN pg_type at ON at.oid = a.atttypid LEFT JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND c.relkind = 'c' AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
ORDER BY c.relname, a.attnum`, s.Name, func(rows *sql.Rows) error {
		var name string
		a := &schemycro.Column{}
		if err := rows.Scan(&name, &a.Name, &a.Type, &a.Collation); err != nil {
			return err
		}
		if len(s.Types) == 0 || s.Types[len(s.Types)-1].Name != name {
			s.Types = append(s.Types, &schemycro.CompositeType{Name: name})
		}
		t := s.Types[len(s.Types)-1]
		t.Attributes = append(t.Attributes, a)
		return nil
	})
	for _, t := range s.Types {
		var attrs []string
		for _, a := range t.Attributes {
			attrs = append(attrs, attributeDef(a))
		}
		t.Def = "CREATE TYPE " + quoteIdent(t.Name) + " AS (" + strings.Join(attrs, ", ") + ")"
	}
	return err
}

// attributeDef writes the name, the type and the collation of the attribute a.
func attributeDef(a *schemycro.Column) string {
	def := quoteIdent(a.Name) + " " + a.Type
	if a.Collation != "" {
		def += " COLLATE " + quoteIdent(a.Collation)
	}
	return def
}

// typeNamed returns the composite type of s named name, or nil.
func typeNamed(s *schemycro.Schema, name string) *schemycro.CompositeType {
	for _, t := range s.Types {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// retyped reports whether the composite type t of cur goes, or changes the type of one of its
// attributes, which PostgreSQL refuses while a column holds the type.
func (p *planner) retyped(t *schemycro.CompositeType) bool {
	d := typeNamed(p.des, t.Name)
	if d == nil {
		return true
	}
	for _, a := range t.Attributes {
		if da := (&schemycro.Table{Columns: d.Attributes}).Column(a.Name); da != nil && attributeDef(da) != attributeDef(a) {
			return true
		}
	}
	return false
}

// alterTypes returns the ALTER TYPE statements that change in place the composite types the plan
// keeps: first those that drop the attributes that go and add those that come, which PostgreSQL
// does while columns hold the type, so that the columns cast to text around a change of type (see
// cast) keep the order of their attributes; then those that change the type of attributes. The
// attributes of a type whose attributes keep their types are added last, after the types they
// are of.
func (p *planner) alterTypes() (first, last []string) {
	for _, d := range p.des.Types {
		c := typeNamed(p.cur, d.Name)
		if c == nil {
			continue
		}
		cur, des := &schemycro.Table{Columns: c.Attributes}, &schemycro.Table{Columns: d.Attributes}
		var early, late []string
		for _, a := range c.Attributes {
			if des.Column(a.Name) == nil {
				early = append(early, "DROP ATTRIBUTE "+quoteIdent(a.Name))
			}
		}
		retyped := p.retyped(c)
		for _, a := range d.Attributes {
			switch ca := cur.Column(a.Name); {
			case ca == nil && retyped:
				early = append(early, "ADD ATTRIBUTE "+attributeDef(a))
			case ca == nil:
				late = append(late, "ADD ATTRIBUTE "+attributeDef(a))
			case attributeDef(ca) != attributeDef(a):
				late = append(late, "ALTER ATTRIBUTE "+strings.Replace(attributeDef(a), " ", " TYPE ", 1))
			}
		}
		alter := "ALTER TYPE " + quoteIdent(d.Name) + " "
		if len(early) > 0 {
			first = append(first, alter+strings.Join(early, ", "))
		}
		if len(late) > 0 {
			last = append(last, alter+strings.Join(late, ", "))
		}
	}
	return first, last
}

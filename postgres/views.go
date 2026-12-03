// SPDX-License-Identifier: MIT

package postgres

import (
	"slices"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/deporder"
)

// allViews returns the views and the materialized views of s.
func allViews(s *schemycro.Schema) []*schemycro.View {
	out := slices.Clone(s.Views)
	for _, m := range s.MaterializedViews {
		out = append(out, &m.View)
	}
	return out
}

// views returns the statements that drop the views and materialized views objects decided to
// drop, which run before all others, dependents first, and those that create or replace them,
// which run after all others, each after the views it reads. A materialized view is created
// with its rows and its indexes. A view that was dropped and is created again as the same kind
// of view gets back its owner, privileges and comment (View.Restore).
func (p *planner) views() (drop, create []string) {
	dropOrder := deporder.Views(allViews(p.cur), p.goneViews)
	for i := len(dropOrder) - 1; i >= 0; i-- {
		name := dropOrder[i].Name
		if p.cur.MaterializedView(name) != nil {
			drop = append(drop, "DROP MATERIALIZED VIEW "+quoteIdent(name))
		} else {
			drop = append(drop, "DROP VIEW "+quoteIdent(name))
		}
	}
	made := map[string]bool{}
	for _, v := range allViews(p.des) {
		exists := p.cur.View(v.Name) != nil || p.cur.MaterializedView(v.Name) != nil
		if !exists || p.goneViews[v.Name] || p.replacedViews[v.Name] {
			made[v.Name] = true
		}
	}
	for _, v := range deporder.Views(allViews(p.des), made) {
		if p.replacedViews[v.Name] {
			create = append(create, createView("CREATE OR REPLACE VIEW ", v))
			continue
		}
		if m := p.des.MaterializedView(v.Name); m != nil {
			create = append(create, createView("CREATE MATERIALIZED VIEW ", v)+"\nWITH DATA")
			for _, i := range m.Indexes {
				create = append(create, i.Def)
			}
			if cm := p.cur.MaterializedView(v.Name); cm != nil {
				create = append(create, cm.Restore...)
			}
			continue
		}
		create = append(create, createView("CREATE VIEW ", v))
		if cv := p.cur.View(v.Name); cv != nil {
			create = append(create, cv.Restore...)
		}
	}
	return drop, create
}

// replaceable reports whether CREATE OR REPLACE VIEW can turn cv into dv: dv keeps the columns
// of cv, in order, with their names, types and collations, and may add others after them.
func replaceable(cv, dv *schemycro.View) bool {
	if len(dv.Columns) < len(cv.Columns) {
		return false
	}
	for i, c := range cv.Columns {
		d := dv.Columns[i]
		if c.Name != d.Name || c.Type != d.Type || c.Collation != d.Collation {
			return false
		}
	}
	return true
}

func createView(verb string, v *schemycro.View) string {
	s := verb + quoteIdent(v.Name)
	if v.Options != "" {
		s += " WITH (" + v.Options + ")"
	}
	return s + " AS\n" + v.Def
}

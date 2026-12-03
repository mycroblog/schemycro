// SPDX-License-Identifier: MIT

package postgres

import (
	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/deporder"
)

// views returns the statements that drop the views objects decided to drop, which run before
// all others, dependents first, and those that create or replace views, which run after all
// others, each after the views it reads. A view that was dropped and is created again gets back
// its owner, privileges and comment (View.Restore).
func (p *planner) views() (drop, create []string) {
	dropOrder := deporder.Views(p.cur.Views, p.goneViews)
	for i := len(dropOrder) - 1; i >= 0; i-- {
		drop = append(drop, "DROP VIEW "+quoteIdent(dropOrder[i].Name))
	}
	made := map[string]bool{}
	for _, v := range p.des.Views {
		if p.cur.View(v.Name) == nil || p.goneViews[v.Name] || p.replacedViews[v.Name] {
			made[v.Name] = true
		}
	}
	for _, v := range deporder.Views(p.des.Views, made) {
		if p.replacedViews[v.Name] {
			create = append(create, createView("CREATE OR REPLACE VIEW ", v))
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

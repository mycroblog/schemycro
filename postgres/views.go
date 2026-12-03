// SPDX-License-Identifier: MIT

package postgres

import (
	"github.com/mycroblog/schemycro"
)

// views returns the statements that drop views, which run before all others, and those that
// create or replace views, which run after all others.
//
// A view the plan drops goes first: one that is dropped, one that changes in a way CREATE OR
// REPLACE VIEW cannot make (a column of it goes or changes its name, type or collation), and,
// as PostgreSQL refuses to change what a view reads, one that reads a table that is dropped, a
// column that is dropped or whose type or collation changes, a generated column that is dropped
// and added again, or a view that goes. They are dropped dependents first. The views of des that
// are new or were dropped are then created, and those that change otherwise are replaced, each
// after the views it reads; a view that was dropped and is created again gets back its owner,
// privileges and comment (View.Restore).
func (p *planner) views() (drop, create []string) {
	blocked := map[string]map[string]bool{}
	block := func(table, column string) {
		if blocked[table] == nil {
			blocked[table] = map[string]bool{}
		}
		blocked[table][column] = true
	}
	droppedTable := map[string]bool{}
	gone := map[string]bool{}
	replaced := map[string]bool{}
	for _, c := range p.changes {
		switch c.Kind {
		case schemycro.DropTable:
			droppedTable[c.Table] = true
		case schemycro.DropColumn, schemycro.ChangeColumnType, schemycro.ChangeColumnCollation:
			block(c.Table, c.Object)
		case schemycro.DropView:
			gone[c.Table] = true
		case schemycro.ChangeView:
			if replaceable(p.cur.View(c.Table), p.des.View(c.Table)) {
				replaced[c.Table] = true
			} else {
				gone[c.Table] = true
			}
		}
	}
	for _, ct := range p.cur.Tables {
		if dt := p.des.Table(ct.Name); dt != nil {
			for column := range regenerated(ct, dt) {
				block(ct.Name, column)
			}
		}
	}
	for more := true; more; {
		more = false
		for _, v := range p.cur.Views {
			if gone[v.Name] {
				continue
			}
			for _, u := range v.Uses {
				if droppedTable[u.Relation] || gone[u.Relation] || u.Column != "" && blocked[u.Relation][u.Column] {
					gone[v.Name], more = true, true
					delete(replaced, v.Name)
					break
				}
			}
		}
	}

	dropOrder := dependencyOrder(p.cur.Views, gone)
	for i := len(dropOrder) - 1; i >= 0; i-- {
		drop = append(drop, "DROP VIEW "+quoteIdent(dropOrder[i].Name))
	}
	made := map[string]bool{}
	for _, v := range p.des.Views {
		if p.cur.View(v.Name) == nil || gone[v.Name] || replaced[v.Name] {
			made[v.Name] = true
		}
	}
	for _, v := range dependencyOrder(p.des.Views, made) {
		if replaced[v.Name] {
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

// dependencyOrder returns the views of views whose names are in set, each after the views of the
// set it reads, and otherwise in the order of views.
func dependencyOrder(views []*schemycro.View, set map[string]bool) []*schemycro.View {
	byName := map[string]*schemycro.View{}
	for _, v := range views {
		byName[v.Name] = v
	}
	var out []*schemycro.View
	done := map[string]bool{}
	var visit func(v *schemycro.View)
	visit = func(v *schemycro.View) {
		if done[v.Name] {
			return
		}
		done[v.Name] = true
		for _, u := range v.Uses {
			if d := byName[u.Relation]; d != nil && set[d.Name] {
				visit(d)
			}
		}
		out = append(out, v)
	}
	for _, v := range views {
		if set[v.Name] {
			visit(v)
		}
	}
	return out
}

func createView(verb string, v *schemycro.View) string {
	s := verb + quoteIdent(v.Name)
	if v.Options != "" {
		s += " WITH (" + v.Options + ")"
	}
	return s + " AS\n" + v.Def
}

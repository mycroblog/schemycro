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

// madeViews returns the names of the views and materialized views the plan creates or replaces.
func (p *planner) madeViews() map[string]bool {
	made := map[string]bool{}
	for _, v := range allViews(p.des) {
		exists := p.cur.View(v.Name) != nil || p.cur.MaterializedView(v.Name) != nil
		if !exists || p.goneViews[v.Name] || p.replacedViews[v.Name] {
			made[v.Name] = true
		}
	}
	return made
}

// lateFunctions fills p.lateFns with the functions the plan creates or replaces that read a view
// it creates or replaces, or call such a function: views creates them, with the views, and not
// creates. It fills p.earlyFns with the functions the plan drops that read a view it drops, or
// call such a function: views drops them, with the views, and not drops.
func (p *planner) lateFunctions() {
	p.lateFns, p.earlyFns = map[string]bool{}, map[string]bool{}
	fill := func(set, fns, views map[string]bool, functions []*schemycro.Function) {
		for more := true; more; {
			more = false
			for _, f := range functions {
				sig := f.Signature()
				if fns[sig] && !set[sig] && (p.calls(f.DependsOn, set) ||
					slices.ContainsFunc(f.Uses, func(u schemycro.Use) bool { return views[u.Relation] })) {
					set[sig], more = true, true
				}
			}
		}
	}
	fill(p.lateFns, p.made(), p.madeViews(), p.des.Functions)
	fill(p.earlyFns, p.goneFns, p.goneViews, p.cur.Functions)
}

// object is a view, a materialized view, or a function.
type object struct {
	v *schemycro.View
	f *schemycro.Function
}

// needs reports whether a needs b to exist: a reads the view b or calls the function b.
func (a object) needs(b object) bool {
	var uses []schemycro.Use
	var calls []string
	if a.v != nil {
		uses, calls = a.v.Uses, a.v.DependsOn
	} else {
		uses, calls = a.f.Uses, a.f.DependsOn
	}
	if b.v != nil {
		return slices.ContainsFunc(uses, func(u schemycro.Use) bool { return u.Relation == b.v.Name })
	}
	return slices.Contains(calls, b.f.Signature())
}

// ordered returns the views of s named in views, in dependency order, and the functions of s
// whose signatures are in fns, each after what it needs.
func ordered(s *schemycro.Schema, views, fns map[string]bool) []object {
	var in []object
	for _, v := range deporder.Views(allViews(s), views) {
		in = append(in, object{v: v})
	}
	for _, f := range s.Functions {
		if fns[f.Signature()] {
			in = append(in, object{f: f})
		}
	}
	var out []object
	done := make([]bool, len(in))
	var visit func(i int)
	visit = func(i int) {
		if done[i] {
			return
		}
		done[i] = true
		for j := range in {
			if j != i && in[i].needs(in[j]) {
				visit(j)
			}
		}
		out = append(out, in[i])
	}
	for i := range in {
		visit(i)
	}
	return out
}

// views returns the statements that drop the views and materialized views objects decided to
// drop, with the functions of p.earlyFns, which run before all others, dependents first, and
// those that create or replace them, with the functions of p.lateFns, which run after all others,
// each after what it needs. A materialized view is created with its rows and its indexes. A view
// that was dropped and is created again as the same kind of view gets back its owner, privileges
// and comment (its owner), and so does a function.
func (p *planner) views() (drop, create []string) {
	gone := ordered(p.cur, p.goneViews, p.earlyFns)
	for i := len(gone) - 1; i >= 0; i-- {
		switch o := gone[i]; {
		case o.f != nil:
			drop = append(drop, p.dropRoutine(o.f))
		case p.cur.MaterializedView(o.v.Name) != nil:
			drop = append(drop, "DROP MATERIALIZED VIEW "+quoteIdent(o.v.Name))
		default:
			drop = append(drop, "DROP VIEW "+quoteIdent(o.v.Name))
		}
	}
	for _, o := range ordered(p.des, p.madeViews(), p.lateFns) {
		create = append(create, p.createObject(o.v, o.f)...)
	}
	return drop, create
}

// createObject returns the statements that create or replace the view v, or else the function
// f, with what they get back when the plan dropped them.
func (p *planner) createObject(v *schemycro.View, f *schemycro.Function) []string {
	if f != nil {
		return p.define(f)
	}
	if p.replacedViews[v.Name] {
		return []string{createView("CREATE OR REPLACE VIEW ", v)}
	}
	if m := p.des.MaterializedView(v.Name); m != nil {
		out := []string{createView("CREATE MATERIALIZED VIEW ", v) + "\nWITH DATA"}
		out = append(out, materializedSettings(nil, m)...)
		for _, i := range m.Indexes {
			out = append(out, i.Def)
		}
		if cm := p.cur.MaterializedView(v.Name); cm != nil && cm.Owner != "" {
			out = append(out, "ALTER MATERIALIZED VIEW "+quoteIdent(v.Name)+" OWNER TO "+cm.Owner)
		}
		return out
	}
	out := []string{createView("CREATE VIEW ", v)}
	if cv := p.cur.View(v.Name); cv != nil && cv.Owner != "" {
		out = append(out, "ALTER VIEW "+quoteIdent(v.Name)+" OWNER TO "+cv.Owner)
	}
	return out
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

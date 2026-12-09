// SPDX-License-Identifier: MIT

package diff

import (
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// commented is an object that can carry a comment: the name of the table, view or other object
// it is or belongs to, its key (see comments), its comment, and its privileges if it can have
// some.
type commented struct {
	table, key, comment string
	privileges          *[]string
}

// comments lists the objects of s that can carry a comment, and the privileges of those that
// can have some. A key names the object and its kind, such as "table t", "column t.c" (of a
// table, a view, a materialized view or a composite type), "constraint t.k" (of a table or a
// domain), "index i", "trigger t.x", or the Signature of a function, a domain, a type or another
// object that has one.
func comments(s *schemycro.Schema) []commented {
	var out []commented
	add := func(table, key, comment string) { out = append(out, commented{table, key, comment, nil}) }
	granted := func(table, key, comment string, privileges *[]string) {
		out = append(out, commented{table, key, comment, privileges})
	}
	columns := func(owner string, cs []*schemycro.Column) {
		for _, c := range cs {
			granted(owner, "column "+owner+"."+c.Name, c.Comment, &c.Privileges)
		}
	}
	for _, t := range s.Tables {
		granted(t.Name, "table "+t.Name, t.Comment, &t.Privileges)
		columns(t.Name, t.Columns)
		for _, k := range t.Constraints {
			add(t.Name, "constraint "+t.Name+"."+k.Name, k.Comment)
		}
		for _, i := range t.Indexes {
			add(t.Name, "index "+i.Name, i.Comment)
		}
		for _, tg := range t.Triggers {
			add(t.Name, "trigger "+t.Name+"."+tg.Name, tg.Comment)
		}
		for _, p := range t.Policies {
			add(t.Name, "policy "+t.Name+"."+p.Name, p.Comment)
		}
		for _, r := range t.Rules {
			add(t.Name, "rule "+t.Name+"."+r.Name, r.Comment)
		}
		for _, st := range t.Statistics {
			add(t.Name, "statistics "+st.Name, st.Comment)
		}
	}
	view := func(kind string, v *schemycro.View) {
		granted(v.Name, kind+" "+v.Name, v.Comment, &v.Privileges)
		columns(v.Name, v.Columns)
		for _, tg := range v.Triggers {
			add(v.Name, "trigger "+v.Name+"."+tg.Name, tg.Comment)
		}
		for _, r := range v.Rules {
			add(v.Name, "rule "+v.Name+"."+r.Name, r.Comment)
		}
	}
	for _, v := range s.Views {
		view("view", v)
	}
	for _, m := range s.MaterializedViews {
		view("materialized view", &m.View)
		for _, i := range m.Indexes {
			add(m.Name, "index "+i.Name, i.Comment)
		}
	}
	for _, f := range s.Functions {
		granted(f.Signature(), f.Signature(), f.Comment, &f.Privileges)
	}
	for _, c := range s.Collations {
		add(c.Name, "collation "+c.Name, c.Comment)
	}
	for _, o := range s.Operators {
		add(o.Signature(), o.Signature(), o.Comment)
	}
	for _, c := range s.OperatorClasses {
		add(c.Signature(), c.Signature(), c.Comment)
	}
	for _, f := range s.OperatorFamilies {
		add(f.Signature(), f.Signature(), f.Comment)
	}
	for _, d := range s.TextSearchDictionaries {
		add(d.Name, d.Signature(), d.Comment)
	}
	for _, c := range s.TextSearchConfigurations {
		add(c.Name, c.Signature(), c.Comment)
	}
	for _, c := range s.Conversions {
		add(c.Name, c.Signature(), c.Comment)
	}
	for _, d := range s.Domains {
		granted(d.Name, d.Signature(), d.Comment, &d.Privileges)
		for _, k := range d.Checks {
			add(d.Name, "constraint "+d.Name+"."+k.Name, k.Comment)
		}
	}
	for _, t := range s.Types {
		granted(t.Name, t.Signature(), t.Comment, &t.Privileges)
		for _, a := range t.Attributes {
			add(t.Name, "column "+t.Name+"."+a.Name, a.Comment)
		}
	}
	for _, r := range s.Ranges {
		granted(r.Name, r.Signature(), r.Comment, &r.Privileges)
		if f := r.Canonical; f != nil {
			granted(r.Name, f.Signature(), f.Comment, &f.Privileges)
		}
	}
	for _, e := range s.Enums {
		granted(e.Name, e.Signature(), e.Comment, &e.Privileges)
	}
	for _, b := range s.BaseTypes {
		granted(b.Name, b.Signature(), b.Comment, &b.Privileges)
		for _, f := range b.Support {
			granted(b.Name, f.Signature(), f.Comment, &f.Privileges)
		}
	}
	for _, q := range s.Sequences {
		granted(q.Name, q.Signature(), q.Comment, &q.Privileges)
	}
	return out
}

// privilegesText writes privileges as a change shows them.
func privilegesText(p []string) string {
	if len(p) == 0 {
		return "none"
	}
	return strings.Join(p, ", ")
}

// diffPrivileges lists the changes of the privileges of the objects both schemas have that can
// have some, as diffComments does for comments.
func diffPrivileges(current, desired *schemycro.Schema) []schemycro.Change {
	cur := map[string]*[]string{}
	for _, c := range comments(current) {
		cur[c.key] = c.privileges
	}
	var out []schemycro.Change
	for _, d := range comments(desired) {
		c, ok := cur[d.key]
		if !ok || c == nil || d.privileges == nil {
			continue
		}
		if !slices.Equal(*c, *d.privileges) {
			out = append(out, schemycro.Change{Kind: schemycro.ChangePrivileges, Table: d.table, Object: d.key,
				From: privilegesText(*c), To: privilegesText(*d.privileges)})
		}
	}
	return out
}

// diffComments lists the changes of the comments of the objects both schemas have. A change's
// Table is the name of the table, view or other object the object is or belongs to, and Object
// its key (see comments). The comment of an object that comes is part of its addition.
func diffComments(current, desired *schemycro.Schema) []schemycro.Change {
	cur := map[string]string{}
	for _, c := range comments(current) {
		cur[c.key] = c.comment
	}
	var out []schemycro.Change
	for _, d := range comments(desired) {
		if c, ok := cur[d.key]; ok && c != d.comment {
			out = append(out, schemycro.Change{Kind: schemycro.ChangeComment, Table: d.table, Object: d.key, From: c, To: d.comment})
		}
	}
	return out
}

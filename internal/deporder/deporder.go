// SPDX-License-Identifier: MIT

// Package deporder orders the views a plan drops or creates by what they read.
package deporder

import "github.com/mycroblog/schemycro"

// Views returns the views of views whose names are in set, each after the views of the set it
// reads (View.Uses), and otherwise in the order of views. A plan creates views in this order and
// drops them in the reverse one.
func Views(views []*schemycro.View, set map[string]bool) []*schemycro.View {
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

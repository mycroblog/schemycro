// SPDX-License-Identifier: MIT

package deporder_test

import (
	"slices"
	"testing"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/deporder"
)

func TestViews(t *testing.T) {
	uses := func(names ...string) []schemycro.Use {
		var out []schemycro.Use
		for _, n := range names {
			out = append(out, schemycro.Use{Relation: n}, schemycro.Use{Relation: n, Column: "id"})
		}
		return out
	}
	views := []*schemycro.View{
		{Name: "a", Uses: uses("b", "t")},
		{Name: "b", Uses: uses("c")},
		{Name: "c", Uses: uses("t")},
		{Name: "d", Uses: uses("a", "c")},
		{Name: "e"},
	}
	var got []string
	for _, v := range deporder.Views(views, map[string]bool{"a": true, "b": true, "c": true, "d": true}) {
		got = append(got, v.Name)
	}
	if want := []string{"c", "b", "a", "d"}; !slices.Equal(got, want) {
		t.Errorf("Views = %q, want %q", got, want)
	}
	got = nil
	// A view outside the set is not ordered by.
	for _, v := range deporder.Views(views, map[string]bool{"a": true, "c": true}) {
		got = append(got, v.Name)
	}
	if want := []string{"a", "c"}; !slices.Equal(got, want) {
		t.Errorf("Views = %q, want %q", got, want)
	}
}

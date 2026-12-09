// SPDX-License-Identifier: MIT

package diff

import (
	"slices"
	"testing"

	"github.com/mycroblog/schemycro"
)

func TestSortChanges(t *testing.T) {
	want := []schemycro.Change{
		{Kind: schemycro.AddCheck, Table: "a", To: "check (x > 0)"},
		{Kind: schemycro.DropCheck, Table: "a", From: "check (x > 1)"},
		{Kind: schemycro.AddColumn, Table: "a", Object: "b"},
		{Kind: schemycro.ChangeColumnDefault, Table: "a", Object: "c", From: "0", To: "1"},
		{Kind: schemycro.ChangeColumnType, Table: "a", Object: "c", From: "integer", To: "bigint"},
		{Kind: schemycro.DropTable, Table: "b"},
		{Kind: schemycro.AddIndex, Table: "c", Object: "c_x"},
	}
	for i := range len(want) {
		// Every rotation of the reversed list.
		got := slices.Clone(want)
		slices.Reverse(got)
		got = append(got[i:], got[:i]...)
		sortChanges(got)
		if !slices.Equal(got, want) {
			t.Fatalf("sortChanges = %v, want %v", got, want)
		}
	}
}

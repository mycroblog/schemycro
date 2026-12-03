// SPDX-License-Identifier: MIT

package schemycro_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mycroblog/schemycro"
)

func TestDestructive(t *testing.T) {
	destructive := []schemycro.ChangeKind{schemycro.DropTable, schemycro.DropColumn}
	for _, k := range []schemycro.ChangeKind{
		schemycro.AddTable, schemycro.DropTable, schemycro.ChangeTableOptions,
		schemycro.AddColumn, schemycro.AddNotNullColumn, schemycro.DropColumn,
		schemycro.ChangeColumnType, schemycro.SetColumnNotNull, schemycro.DropColumnNotNull,
		schemycro.ChangeColumnDefault, schemycro.ChangeColumnCollation, schemycro.ChangeColumnGenerated,
		schemycro.ChangeColumn,
		schemycro.AddPrimaryKey, schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey,
		schemycro.AddUnique, schemycro.DropUnique, schemycro.ChangeUnique,
		schemycro.AddCheck, schemycro.DropCheck, schemycro.ChangeCheck,
		schemycro.AddForeignKey, schemycro.DropForeignKey, schemycro.ChangeForeignKey,
		schemycro.AddIndex, schemycro.AddUniqueIndex, schemycro.DropIndex,
		schemycro.ChangeIndex, schemycro.ChangeUniqueIndex,
	} {
		want := slices.Contains(destructive, k)
		if got := (schemycro.Change{Kind: k, Table: "t"}).Destructive(); got != want {
			t.Errorf("%s: Destructive() = %v, want %v", k, got, want)
		}
	}
}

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
		schemycro.SortChanges(got)
		if !slices.Equal(got, want) {
			t.Fatalf("SortChanges = %v, want %v", got, want)
		}
	}
}

func TestDiff(t *testing.T) {
	current := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "gone"},
		{
			Name: "t",
			Columns: []*schemycro.Column{
				{Name: "id", Type: "text", NotNull: true},
				{Name: "old", Type: "text"},
				{Name: "n", Type: "text", Default: "'0'"},
				{Name: "g", Type: "integer", Generated: "n + 1"},
			},
			Constraints: []*schemycro.Constraint{
				{Name: "t_pkey", Kind: schemycro.PrimaryKey, Def: "PRIMARY KEY (id)"},
				{Name: "t_n_check", Kind: schemycro.Check, Def: "CHECK (n > 0)"},
			},
			Indexes: []*schemycro.Index{
				{Name: "t_n", Def: "CREATE INDEX t_n ON t USING btree (n)"},
				{Name: "t_old", Def: "CREATE INDEX t_old ON t USING btree (old)"},
			},
		},
	}}
	desired := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "new"},
		{
			Name: "t",
			Columns: []*schemycro.Column{
				{Name: "id", Type: "text", NotNull: true},
				{Name: "n", Type: "integer", NotNull: true},
				{Name: "g", Type: "integer", Generated: "n + 1", GeneratedStored: true},
				{Name: "a", Type: "text", NotNull: true},
				{Name: "b", Type: "text", NotNull: true, Default: "''"},
			},
			Constraints: []*schemycro.Constraint{
				{Name: "t_pkey", Kind: schemycro.PrimaryKey, Def: "PRIMARY KEY (id)"},
				{Name: "t_n_check", Kind: schemycro.Check, Def: "CHECK (n > 1)"},
			},
			Indexes: []*schemycro.Index{
				{Name: "t_n", Unique: true, Def: "CREATE UNIQUE INDEX t_n ON t USING btree (n)"},
			},
		},
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.DropTable, Table: "gone"},
		{Kind: schemycro.AddTable, Table: "new"},
		{Kind: schemycro.AddNotNullColumn, Table: "t", Object: "a"},
		{Kind: schemycro.AddColumn, Table: "t", Object: "b"},
		{Kind: schemycro.ChangeColumnGenerated, Table: "t", Object: "g", From: "n + 1 virtual", To: "n + 1 stored"},
		{Kind: schemycro.ChangeColumnDefault, Table: "t", Object: "n", From: "'0'"},
		{Kind: schemycro.ChangeColumnType, Table: "t", Object: "n", From: "text", To: "integer"},
		{Kind: schemycro.SetColumnNotNull, Table: "t", Object: "n"},
		{Kind: schemycro.DropColumn, Table: "t", Object: "old"},
		{Kind: schemycro.ChangeUniqueIndex, Table: "t", Object: "t_n", From: "CREATE INDEX t_n ON t USING btree (n)", To: "CREATE UNIQUE INDEX t_n ON t USING btree (n)"},
		{Kind: schemycro.ChangeCheck, Table: "t", Object: "t_n_check", From: "CHECK (n > 0)", To: "CHECK (n > 1)"},
		{Kind: schemycro.DropIndex, Table: "t", Object: "t_old", From: "CREATE INDEX t_old ON t USING btree (old)"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestDiffUnnamedConstraints(t *testing.T) {
	table := func(cs ...*schemycro.Constraint) *schemycro.Schema {
		return &schemycro.Schema{Tables: []*schemycro.Table{{Name: "t", Constraints: cs}}}
	}
	got := schemycro.Diff(
		table(&schemycro.Constraint{Kind: schemycro.Check, Column: "a", Def: "check (a > 0)"}),
		table(&schemycro.Constraint{Kind: schemycro.Check, Column: "a", Def: "check (a > 1)"}),
	)
	want := []schemycro.Change{
		{Kind: schemycro.AddCheck, Table: "t", Object: "a", To: "check (a > 1)"},
		{Kind: schemycro.DropCheck, Table: "t", Object: "a", From: "check (a > 0)"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
}

func TestUnsupportedError(t *testing.T) {
	err := fmt.Errorf("inspect: %w", &schemycro.UnsupportedError{Kind: "view", Name: "v"})
	var u *schemycro.UnsupportedError
	if !errors.As(err, &u) || u.Name != "v" || u.Kind != "view" {
		t.Fatalf("errors.As(%v) = %v", err, u)
	}
	if got, want := u.Error(), "schemycro: view v is not supported"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

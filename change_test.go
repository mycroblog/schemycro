// SPDX-License-Identifier: MIT

package schemycro_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mycroblog/schemycro"
)

func TestDestructive(t *testing.T) {
	destructive := []schemycro.ChangeKind{
		schemycro.DropTable, schemycro.DropColumn, schemycro.DropTypeAttribute,
		schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
	}
	for _, k := range []schemycro.ChangeKind{
		schemycro.AddTable, schemycro.DropTable, schemycro.ChangeTableOptions,
		schemycro.AddColumn, schemycro.AddNotNullColumn, schemycro.DropColumn,
		schemycro.ChangeColumnType, schemycro.SetColumnNotNull, schemycro.DropColumnNotNull,
		schemycro.ChangeColumnDefault, schemycro.ChangeColumnCollation, schemycro.ChangeColumnGenerated,
		schemycro.ChangeColumn, schemycro.ChangeColumnOptions,
		schemycro.AddPrimaryKey, schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey,
		schemycro.AddUnique, schemycro.DropUnique, schemycro.ChangeUnique,
		schemycro.AddCheck, schemycro.DropCheck, schemycro.ChangeCheck,
		schemycro.AddForeignKey, schemycro.DropForeignKey, schemycro.ChangeForeignKey,
		schemycro.AddExclusion, schemycro.DropExclusion, schemycro.ChangeExclusion,
		schemycro.AddIndex, schemycro.AddUniqueIndex, schemycro.DropIndex,
		schemycro.ChangeIndex, schemycro.ChangeUniqueIndex,
		schemycro.AddView, schemycro.DropView, schemycro.ChangeView,
		schemycro.AddMaterializedView, schemycro.DropMaterializedView, schemycro.ChangeMaterializedView,
		schemycro.AddStatistics, schemycro.DropStatistics, schemycro.ChangeStatistics,
		schemycro.ChangeRowSecurity, schemycro.AddPolicy, schemycro.DropPolicy, schemycro.ChangePolicy,
		schemycro.AddRule, schemycro.DropRule, schemycro.ChangeRule,
		schemycro.AddCollation, schemycro.DropCollation, schemycro.ChangeCollation,
		schemycro.AddOperator, schemycro.DropOperator, schemycro.ChangeOperator,
		schemycro.AddOperatorClass, schemycro.DropOperatorClass, schemycro.ChangeOperatorClass,
		schemycro.AddOperatorFamily, schemycro.DropOperatorFamily,
		schemycro.AddTextSearchDictionary, schemycro.DropTextSearchDictionary, schemycro.ChangeTextSearchDictionary,
		schemycro.AddTextSearchConfiguration, schemycro.DropTextSearchConfiguration,
		schemycro.ChangeTextSearchConfiguration,
		schemycro.AddDomain, schemycro.DropDomain, schemycro.ChangeDomainType, schemycro.ChangeDomainCollation,
		schemycro.ChangeDomainDefault, schemycro.SetDomainNotNull, schemycro.DropDomainNotNull,
		schemycro.AddDomainCheck, schemycro.DropDomainCheck, schemycro.ChangeDomainCheck,
		schemycro.AddType, schemycro.DropType, schemycro.AddTypeAttribute, schemycro.DropTypeAttribute,
		schemycro.ChangeTypeAttribute,
		schemycro.AddRange, schemycro.DropRange, schemycro.ChangeRange,
		schemycro.AddSequence, schemycro.DropSequence, schemycro.ChangeSequence,
		schemycro.AddIdentity, schemycro.DropIdentity, schemycro.ChangeIdentity,
		schemycro.ChangeComment, schemycro.ChangePrivileges,
		schemycro.AddTrigger, schemycro.DropTrigger, schemycro.ChangeTrigger, schemycro.ChangeTriggerEnabled,
		schemycro.AddFunction, schemycro.DropFunction, schemycro.ChangeFunction,
		schemycro.AttachPartition, schemycro.DetachPartition,
		schemycro.AddVirtualTable, schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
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

func TestDiffViews(t *testing.T) {
	uses := []schemycro.Use{{Relation: "t"}, {Relation: "t", Column: "a"}}
	current := &schemycro.Schema{
		Tables: []*schemycro.Table{{Name: "t"}},
		Views: []*schemycro.View{
			{Name: "gone", Def: "SELECT 1"},
			{Name: "query", Def: "SELECT t.a FROM t", Uses: uses},
			{Name: "options", Def: "SELECT t.a FROM t", Uses: uses},
			{Name: "same", Def: "SELECT t.a FROM t", Options: "security_barrier=true", Uses: uses},
			{Name: "uses", Def: "SELECT t.a FROM t", Uses: uses},
		},
	}
	desired := &schemycro.Schema{
		Tables: []*schemycro.Table{{Name: "t"}},
		Views: []*schemycro.View{
			{Name: "new", Def: "SELECT 2"},
			{Name: "query", Def: "SELECT t.a, t.b FROM t", Uses: uses},
			{Name: "options", Def: "SELECT t.a FROM t", Options: "check_option=local", Uses: uses},
			{Name: "same", Def: "SELECT t.a FROM t", Options: "security_barrier=true", Uses: uses},
			{Name: "uses", Def: "SELECT t.a FROM t", Uses: []schemycro.Use{{Relation: "t"}}},
		},
	}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.DropView, Table: "gone", From: "SELECT 1"},
		{Kind: schemycro.AddView, Table: "new", To: "SELECT 2"},
		{Kind: schemycro.ChangeView, Table: "options", From: "SELECT t.a FROM t", To: "SELECT t.a FROM t with (check_option=local)"},
		{Kind: schemycro.ChangeView, Table: "query", From: "SELECT t.a FROM t", To: "SELECT t.a, t.b FROM t"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestDiffEnums(t *testing.T) {
	enum := func(name string, labels ...string) *schemycro.EnumType {
		return &schemycro.EnumType{Name: name, Labels: labels, Def: name + " " + strings.Join(labels, ",")}
	}
	current := &schemycro.Schema{Enums: []*schemycro.EnumType{
		enum("added", "a", "c"), enum("dropped", "a", "b"), enum("empty"), enum("gone", "x"),
		enum("moved", "a", "b"), enum("same", "a", "b"),
	}}
	desired := &schemycro.Schema{Enums: []*schemycro.EnumType{
		enum("added", "z", "a", "b", "c"), enum("dropped", "a"), enum("empty", "a"),
		enum("moved", "b", "a"), enum("new", "n"), enum("same", "a", "b"),
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.AddEnumValue, Table: "added", Object: "b", To: "b"},
		{Kind: schemycro.AddEnumValue, Table: "added", Object: "z", To: "z"},
		{Kind: schemycro.ChangeEnum, Table: "dropped", From: "dropped a,b", To: "dropped a"},
		{Kind: schemycro.AddEnumValue, Table: "empty", Object: "a", To: "a"},
		{Kind: schemycro.DropEnum, Table: "gone", From: "gone x"},
		{Kind: schemycro.ChangeEnum, Table: "moved", From: "moved a,b", To: "moved b,a"},
		{Kind: schemycro.AddEnum, Table: "new", To: "new n"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestDiffRangesWithCanonicalFunctions(t *testing.T) {
	canonical := func(def string) *schemycro.Function { return &schemycro.Function{Name: "c", Args: "r", Def: def} }
	current := &schemycro.Schema{Ranges: []*schemycro.RangeType{
		{Name: "r", Def: "CREATE TYPE r AS RANGE (CANONICAL = c)", Canonical: canonical("CREATE FUNCTION c")},
		{Name: "s", Def: "CREATE TYPE s AS RANGE (CANONICAL = c)", Canonical: canonical("CREATE FUNCTION c")},
	}}
	desired := &schemycro.Schema{Ranges: []*schemycro.RangeType{
		{Name: "r", Def: "CREATE TYPE r AS RANGE (CANONICAL = c)", Canonical: canonical("CREATE FUNCTION c COST 2")},
		{Name: "s", Def: "CREATE TYPE s AS RANGE (CANONICAL = c)", Canonical: canonical("CREATE FUNCTION c")},
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{{Kind: schemycro.ChangeRange, Table: "r",
		From: "CREATE FUNCTION c;\nCREATE TYPE r AS RANGE (CANONICAL = c)",
		To:   "CREATE FUNCTION c COST 2;\nCREATE TYPE r AS RANGE (CANONICAL = c)"}}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
}

func TestDiffBaseTypes(t *testing.T) {
	support := func(def string) []*schemycro.Function {
		return []*schemycro.Function{{Name: "b_in", Args: "cstring", Def: def}}
	}
	current := &schemycro.Schema{BaseTypes: []*schemycro.BaseType{
		{Name: "b", Def: "CREATE TYPE b (INPUT = b_in)", Support: support("CREATE FUNCTION b_in")},
		{Name: "gone", Def: "CREATE TYPE gone"},
		{Name: "same", Def: "CREATE TYPE same (INPUT = b_in)", Support: support("CREATE FUNCTION b_in")},
	}}
	desired := &schemycro.Schema{BaseTypes: []*schemycro.BaseType{
		{Name: "b", Def: "CREATE TYPE b (INPUT = b_in)", Support: support("CREATE FUNCTION b_in COST 2")},
		{Name: "new", Def: "CREATE TYPE new"},
		{Name: "same", Def: "CREATE TYPE same (INPUT = b_in)", Support: support("CREATE FUNCTION b_in")},
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.ChangeBaseType, Table: "b",
			From: "CREATE FUNCTION b_in;\nCREATE TYPE b (INPUT = b_in)", To: "CREATE FUNCTION b_in COST 2;\nCREATE TYPE b (INPUT = b_in)"},
		{Kind: schemycro.DropBaseType, Table: "gone", From: "CREATE TYPE gone"},
		{Kind: schemycro.AddBaseType, Table: "new", To: "CREATE TYPE new"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
}

func TestDiffFunctions(t *testing.T) {
	def := func(sig, body string) string { return "CREATE OR REPLACE FUNCTION " + sig + " " + body }
	current := &schemycro.Schema{Functions: []*schemycro.Function{
		{Name: "f", Args: "integer", Def: def("f(integer)", "RETURN 1")},
		{Name: "f", Args: "text", Def: def("f(text)", "RETURN 1")},
		{Name: "gone", Def: def("gone()", "RETURN 1")},
		{Name: "p", Args: "integer", Kind: "procedure", Def: "CREATE OR REPLACE PROCEDURE p(integer) BEGIN ATOMIC END",
			Uses: []schemycro.Use{{Relation: "t"}}},
	}}
	desired := &schemycro.Schema{Functions: []*schemycro.Function{
		{Name: "f", Args: "integer", Def: def("f(integer)", "RETURN 2")},
		{Name: "f", Args: "text", Def: def("f(text)", "RETURN 1")},
		{Name: "f", Args: "bigint", Def: def("f(bigint)", "RETURN 1")},
		{Name: "p", Args: "integer", Kind: "procedure", Def: "CREATE OR REPLACE PROCEDURE p(integer) BEGIN ATOMIC END"},
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.AddFunction, Table: "f(bigint)", To: def("f(bigint)", "RETURN 1")},
		{Kind: schemycro.ChangeFunction, Table: "f(integer)", From: def("f(integer)", "RETURN 1"), To: def("f(integer)", "RETURN 2")},
		{Kind: schemycro.DropFunction, Table: "gone()", From: def("gone()", "RETURN 1")},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestUnsupportedError(t *testing.T) {
	err := fmt.Errorf("inspect: %w", &schemycro.UnsupportedError{Kind: "foreign table", Name: "v"})
	var u *schemycro.UnsupportedError
	if !errors.As(err, &u) || u.Name != "v" || u.Kind != "foreign table" {
		t.Fatalf("errors.As(%v) = %v", err, u)
	}
	if got, want := u.Error(), "schemycro: foreign table v is not supported"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestDiffTriggers(t *testing.T) {
	tg := func(name, def string) *schemycro.Trigger { return &schemycro.Trigger{Name: name, Def: def} }
	current := &schemycro.Schema{
		Tables: []*schemycro.Table{
			{Name: "t", Triggers: []*schemycro.Trigger{tg("gone", "G"), tg("changed", "C1"), tg("same", "S")}},
			{Name: "dropped", Triggers: []*schemycro.Trigger{tg("x", "X")}},
			{Name: "u"},
		},
		Views: []*schemycro.View{
			{Name: "v", Def: "SELECT 1", Triggers: []*schemycro.Trigger{tg("instead", "I1")}},
			{Name: "w", Def: "SELECT 1", Triggers: []*schemycro.Trigger{tg("gone", "G")}},
		},
	}
	desired := &schemycro.Schema{
		Tables: []*schemycro.Table{
			{Name: "t", Triggers: []*schemycro.Trigger{tg("same", "S"), tg("changed", "C2"), tg("new", "N")}},
			{Name: "added", Triggers: []*schemycro.Trigger{tg("y", "Y")}},
			// A trigger of the same name on another table is another trigger.
			{Name: "u", Triggers: []*schemycro.Trigger{tg("gone", "G")}},
		},
		Views: []*schemycro.View{
			{Name: "v", Def: "SELECT 1", Triggers: []*schemycro.Trigger{tg("instead", "I2")}},
			{Name: "w", Def: "SELECT 2"},
			{Name: "new", Def: "SELECT 1", Triggers: []*schemycro.Trigger{tg("z", "Z")}},
		},
	}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.AddTable, Table: "added"},
		{Kind: schemycro.DropTable, Table: "dropped"},
		{Kind: schemycro.AddView, Table: "new", To: "SELECT 1"},
		{Kind: schemycro.ChangeTrigger, Table: "t", Object: "changed", From: "C1", To: "C2"},
		{Kind: schemycro.DropTrigger, Table: "t", Object: "gone", From: "G"},
		{Kind: schemycro.AddTrigger, Table: "t", Object: "new", To: "N"},
		{Kind: schemycro.AddTrigger, Table: "u", Object: "gone", To: "G"},
		{Kind: schemycro.ChangeTrigger, Table: "v", Object: "instead", From: "I1", To: "I2"},
		{Kind: schemycro.ChangeView, Table: "w", From: "SELECT 1", To: "SELECT 2"},
		{Kind: schemycro.DropTrigger, Table: "w", Object: "gone", From: "G"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestDiffMaterializedViews(t *testing.T) {
	mv := func(name, def, options string, indexes ...*schemycro.Index) *schemycro.MaterializedView {
		return &schemycro.MaterializedView{View: schemycro.View{Name: name, Def: def, Options: options}, Indexes: indexes}
	}
	ix := func(name, def string, unique bool) *schemycro.Index {
		return &schemycro.Index{Name: name, Def: def, Unique: unique}
	}
	current := &schemycro.Schema{MaterializedViews: []*schemycro.MaterializedView{
		mv("gone", "SELECT 1", "", ix("gone_i", "I", false)),
		mv("query", "SELECT 1", "", ix("query_i", "Q", false)),
		mv("options", "SELECT 1", ""),
		mv("indexes", "SELECT 1", "", ix("i_gone", "G", false), ix("i_changed", "C", false), ix("i_same", "S", true)),
	}}
	desired := &schemycro.Schema{MaterializedViews: []*schemycro.MaterializedView{
		mv("new", "SELECT 2", "", ix("new_i", "N", false)),
		mv("query", "SELECT 2", "", ix("query_i", "Q", false)),
		mv("options", "SELECT 1", "fillfactor=50"),
		mv("indexes", "SELECT 1", "", ix("i_changed", "C2", true), ix("i_same", "S", true), ix("i_new", "N", false)),
	}}
	got := schemycro.Diff(current, desired)
	want := []schemycro.Change{
		{Kind: schemycro.DropMaterializedView, Table: "gone", From: "SELECT 1"},
		{Kind: schemycro.ChangeUniqueIndex, Table: "indexes", Object: "i_changed", From: "C", To: "C2"},
		{Kind: schemycro.DropIndex, Table: "indexes", Object: "i_gone", From: "G"},
		{Kind: schemycro.AddIndex, Table: "indexes", Object: "i_new", To: "N"},
		{Kind: schemycro.AddMaterializedView, Table: "new", To: "SELECT 2"},
		{Kind: schemycro.ChangeMaterializedView, Table: "options", From: "SELECT 1", To: "SELECT 1 with (fillfactor=50)"},
		{Kind: schemycro.ChangeMaterializedView, Table: "query", From: "SELECT 1", To: "SELECT 2"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %v\nwant %v", got, want)
	}
	if again := schemycro.Diff(desired, desired); len(again) != 0 {
		t.Errorf("Diff of a schema with itself = %v", again)
	}
}

func TestDiffPartitions(t *testing.T) {
	col := func(names ...string) []*schemycro.Column {
		var out []*schemycro.Column
		for _, n := range names {
			out = append(out, &schemycro.Column{Name: n, Type: "integer"})
		}
		return out
	}
	check := func(name, def string, inherited bool) *schemycro.Constraint {
		return &schemycro.Constraint{Name: name, Kind: schemycro.Check, Def: def, Inherited: inherited}
	}
	fk := &schemycro.Constraint{Name: "p_a_fkey", Kind: schemycro.ForeignKey, Def: "FOREIGN KEY (a) REFERENCES r(id)", Inherited: true}
	index := func(name, def string, inherited bool) *schemycro.Index {
		return &schemycro.Index{Name: name, Def: def, Inherited: inherited}
	}
	current := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "p", PartitionBy: "RANGE (a)", Columns: col("a")},
		// p1 stays a partition: what it has from p is not compared.
		{Name: "p1", PartitionOf: "p", PartitionBound: "FOR VALUES FROM (0) TO (10)", Columns: col("a"),
			Constraints: []*schemycro.Constraint{check("p_a_check", "CHECK (a > 0)", true)},
			Indexes:     []*schemycro.Index{index("p1_a_idx", "CREATE INDEX p1_a_idx ON p1 (a)", true)}},
		// p2 gets another bound: it is compared whole.
		{Name: "p2", PartitionOf: "p", PartitionBound: "FOR VALUES FROM (10) TO (20)", Columns: col("a")},
		// t becomes a partition: it keeps its index, which is the one p gives it, and its check.
		{Name: "t", Columns: col("a", "b"),
			Constraints: []*schemycro.Constraint{check("t_b_check", "CHECK (b > 0)", false)},
			Indexes:     []*schemycro.Index{index("t_a_idx", "CREATE INDEX t_a_idx ON t (a)", false)}},
	}}
	desired := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "p", PartitionBy: "RANGE (a)", Columns: col("a", "b")},
		{Name: "p1", PartitionOf: "p", PartitionBound: "FOR VALUES FROM (0) TO (10)", Columns: col("a", "b"),
			Constraints: []*schemycro.Constraint{check("p_a_check", "CHECK (a > 1)", true), fk},
			Indexes:     []*schemycro.Index{index("p1_b_idx", "CREATE INDEX p1_b_idx ON p1 (b)", true)}},
		{Name: "p2", PartitionOf: "p", PartitionBound: "FOR VALUES FROM (10) TO (30)", Columns: col("a", "b")},
		{Name: "t", PartitionOf: "p", PartitionBound: "FOR VALUES FROM (30) TO (40)", Columns: col("a", "b"),
			Constraints: []*schemycro.Constraint{check("t_b_check", "CHECK (b > 0)", false), check("p_a_check", "CHECK (a > 1)", true), fk},
			Indexes: []*schemycro.Index{index("t_a_idx", "CREATE INDEX t_a_idx ON t (a)", true),
				index("t_b_idx", "CREATE INDEX t_b_idx ON t (b)", true)}},
	}}
	var got []string
	for _, c := range schemycro.Diff(current, desired) {
		got = append(got, fmt.Sprintf("%s %s.%s %q", c.Kind, c.Table, c.Object, c.To))
	}
	want := []string{
		`add column p.b ""`,
		`attach partition p2. "p FOR VALUES FROM (10) TO (30)"`,
		`detach partition p2. ""`,
		`add column p2.b ""`,
		`attach partition t. "p FOR VALUES FROM (30) TO (40)"`,
		`add check t.p_a_check "CHECK (a > 1)"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("Diff:\n got %q\nwant %q", got, want)
	}
}

func TestDiffRecreatesTablesThatChangeTheirPartitioning(t *testing.T) {
	current := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "p", PartitionBy: "LIST (a)"}, {Name: "q"}, {Name: "s", PartitionBy: "RANGE (a)"}, {Name: "u", PartitionBy: "RANGE (a)"},
		{Name: "p1", PartitionOf: "p", PartitionBound: "FOR VALUES IN (1)"},
		{Name: "s1", PartitionOf: "s", PartitionBound: "FOR VALUES FROM (0) TO (10)"},
		{Name: "u1", PartitionOf: "u", PartitionBound: "FOR VALUES FROM (0) TO (10)"},
	}}
	desired := &schemycro.Schema{Tables: []*schemycro.Table{
		{Name: "p", PartitionBy: "RANGE (b)"}, {Name: "q", PartitionBy: "RANGE (a)"}, {Name: "s"}, {Name: "u", PartitionBy: "RANGE (a)"},
		// p1 keeps the text of its bound, but p is created again: it is detached and attached.
		{Name: "p1", PartitionOf: "p", PartitionBound: "FOR VALUES IN (1)"},
		{Name: "s1"},
		{Name: "u1", PartitionOf: "u", PartitionBound: "FOR VALUES FROM (0) TO (10)"},
	}}
	var got []string
	for _, c := range schemycro.Diff(current, desired) {
		got = append(got, string(c.Kind)+" "+c.Table)
	}
	want := []string{"add table p", "drop table p", "attach partition p1", "detach partition p1", "add table q", "drop table q",
		"add table s", "drop table s", "detach partition s1"}
	if !slices.Equal(got, want) {
		t.Errorf("Diff: got %q, want %q", got, want)
	}
}

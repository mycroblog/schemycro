// SPDX-License-Identifier: MIT

// Package diff compares two schemas of the model. The dialects call it to implement
// schemycro.Dialect.Diff and to plan.
package diff

import (
	"cmp"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

var constraintKinds = map[schemycro.ConstraintKind][3]schemycro.ChangeKind{
	schemycro.PrimaryKey: {schemycro.AddPrimaryKey, schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey},
	schemycro.Unique:     {schemycro.AddUnique, schemycro.DropUnique, schemycro.ChangeUnique},
	schemycro.Check:      {schemycro.AddCheck, schemycro.DropCheck, schemycro.ChangeCheck},
	schemycro.ForeignKey: {schemycro.AddForeignKey, schemycro.DropForeignKey, schemycro.ChangeForeignKey},
	schemycro.Exclusion:  {schemycro.AddExclusion, schemycro.DropExclusion, schemycro.ChangeExclusion},
}

// sortChanges sorts changes by table, then by object, then by kind, from, and to, so that a
// diff lists them in the same order whatever the order of the catalog.
func sortChanges(changes []schemycro.Change) {
	slices.SortStableFunc(changes, func(a, b schemycro.Change) int {
		return cmp.Or(
			cmp.Compare(a.Table, b.Table),
			cmp.Compare(a.Object, b.Object),
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.From, b.From),
			cmp.Compare(a.To, b.To),
		)
	})
}

// Changes lists the changes that turn current into desired, as schemycro.Dialect.Diff
// documents them, sorted by sortChanges.
func Changes(current, desired *schemycro.Schema) []schemycro.Change {
	out := diffCollations(current.Collations, desired.Collations)
	out = append(out, diffOperators(current, desired)...)
	out = append(out, diffTextSearch(current, desired)...)
	out = append(out, diffConversions(current.Conversions, desired.Conversions)...)
	out = append(out, diffDomains(current.Domains, desired.Domains)...)
	out = append(out, diffTypes(current.Types, desired.Types)...)
	out = append(out, diffRanges(current.Ranges, desired.Ranges)...)
	out = append(out, diffEnums(current.Enums, desired.Enums)...)
	out = append(out, diffBaseTypes(current.BaseTypes, desired.BaseTypes)...)
	out = append(out, diffSequences(current.Sequences, desired.Sequences)...)
	for _, cf := range current.Functions {
		if desired.Function(cf.Signature()) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropFunction, Table: cf.Signature(), From: cf.Def})
		}
	}
	for _, df := range desired.Functions {
		switch cf := current.Function(df.Signature()); {
		case cf == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddFunction, Table: df.Signature(), To: df.Def})
		case cf.Def != df.Def || cf.Kind != df.Kind:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeFunction, Table: df.Signature(), From: cf.Def, To: df.Def})
		}
	}
	for _, cv := range current.VirtualTables {
		if desired.VirtualTable(cv.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropVirtualTable, Table: cv.Name, From: cv.Def})
		}
	}
	for _, dv := range desired.VirtualTables {
		switch cv := current.VirtualTable(dv.Name); {
		case cv == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddVirtualTable, Table: dv.Name, To: dv.Def})
		case cv.Def != dv.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeVirtualTable, Table: dv.Name, From: cv.Def, To: dv.Def})
		}
	}
	for _, cv := range current.Views {
		if desired.View(cv.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropView, Table: cv.Name, From: viewDef(cv)})
		}
	}
	for _, dv := range desired.Views {
		switch cv := current.View(dv.Name); {
		case cv == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddView, Table: dv.Name, To: viewDef(dv)})
		case viewDef(cv) != viewDef(dv):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeView, Table: dv.Name, From: viewDef(cv), To: viewDef(dv)})
			out = append(out, diffRules(dv.Name, cv.Rules, dv.Rules)...)
			out = append(out, diffTriggers(dv.Name, cv.Triggers, dv.Triggers)...)
		default:
			out = append(out, diffRules(dv.Name, cv.Rules, dv.Rules)...)
			out = append(out, diffTriggers(dv.Name, cv.Triggers, dv.Triggers)...)
		}
	}
	for _, cm := range current.MaterializedViews {
		if desired.MaterializedView(cm.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropMaterializedView, Table: cm.Name, From: viewDef(&cm.View)})
		}
	}
	for _, dm := range desired.MaterializedViews {
		cm := current.MaterializedView(dm.Name)
		switch {
		case cm == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddMaterializedView, Table: dm.Name, To: viewDef(&dm.View)})
			continue
		case viewDef(&cm.View) != viewDef(&dm.View):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeMaterializedView, Table: dm.Name, From: viewDef(&cm.View), To: viewDef(&dm.View)})
		}
		out = append(out, diffIndexes(dm.Name, cm.Indexes, dm.Indexes)...)
		cur := &schemycro.Table{Columns: cm.Columns}
		for _, dc := range dm.Columns {
			if cc := cur.Column(dc.Name); cc != nil {
				if from, to := columnOptions(cc), columnOptions(dc); from != to {
					out = append(out, schemycro.Change{Kind: schemycro.ChangeColumnOptions, Table: dm.Name, Object: dc.Name, From: from, To: to})
				}
			}
		}
	}
	// A table that becomes partitioned, stops being partitioned or changes its partition key is
	// dropped and created again; its partitions are detached from it and attached to the new
	// one, or become tables of their own.
	for _, ct := range current.Tables {
		if dt := desired.Table(ct.Name); dt == nil || dt.PartitionBy != ct.PartitionBy {
			out = append(out, schemycro.Change{Kind: schemycro.DropTable, Table: ct.Name})
		}
	}
	for _, dt := range desired.Tables {
		ct := current.Table(dt.Name)
		if ct == nil || dt.PartitionBy != ct.PartitionBy {
			out = append(out, schemycro.Change{Kind: schemycro.AddTable, Table: dt.Name})
			continue
		}
		parent := current.Table(ct.PartitionOf)
		again := parent != nil && desired.Table(parent.Name) != nil && desired.Table(parent.Name).PartitionBy != parent.PartitionBy
		out = append(out, diffPartitions(ct, dt, again)...)
	}
	out = append(out, diffComments(current, desired)...)
	out = append(out, diffPrivileges(current, desired)...)
	sortChanges(out)
	return out
}

// diffPartitions lists the changes of the table ct into dt, where either is a partition: the
// partitions it detaches and attaches, then the changes of the table. A partition of a table
// that is created again (again) is detached from it and attached to the new one. The columns of
// a partition that keeps its partitioned table and bound follow its partitioned table's, and what
// it has from its partitioned table is not compared. A table that becomes a partition, or that
// is detached to be attached again, is compared whole, except that it is not given what its
// partitioned table gives it when it is attached, other than its checks, which ATTACH PARTITION
// needs; a partition detached makes what it had from its partitioned table its own.
func diffPartitions(ct, dt *schemycro.Table, again bool) []schemycro.Change {
	var out []schemycro.Change
	from, to := partition(ct), partition(dt)
	moves := from != to || again
	if moves && from != "" {
		out = append(out, schemycro.Change{Kind: schemycro.DetachPartition, Table: dt.Name, From: from})
	}
	if moves && to != "" {
		out = append(out, schemycro.Change{Kind: schemycro.AttachPartition, Table: dt.Name, To: to})
	}
	switch {
	case !moves && to != "":
		ct, dt = local(ct, nil), local(dt, nil)
		ct.Columns, dt.Columns = nil, nil
	case dt.PartitionOf != "":
		dt = local(dt, ct)
	}
	return append(out, diffTable(ct, dt)...)
}

// partition describes the partitioned table and the bound of the partition t, or is empty.
func partition(t *schemycro.Table) string {
	if t.PartitionOf == "" {
		return ""
	}
	return t.PartitionOf + " " + t.PartitionBound
}

// local returns a copy of the partition t without the constraints and indexes it has from its
// partitioned table, other than its checks and those that keep has the same when keep, the
// table it is before it becomes a partition, is not nil.
func local(t, keep *schemycro.Table) *schemycro.Table {
	out := *t
	out.Constraints, out.Indexes = nil, nil
	for _, k := range t.Constraints {
		if !k.Inherited {
			out.Constraints = append(out.Constraints, k)
		} else if keep != nil {
			// ATTACH PARTITION needs the checks of the partitioned table on the table.
			if c := keep.Constraint(k.Key()); k.Kind == schemycro.Check || c != nil && c.Kind == k.Kind && c.Def == k.Def {
				out.Constraints = append(out.Constraints, k)
			}
		}
	}
	for _, i := range t.Indexes {
		if !i.Inherited {
			out.Indexes = append(out.Indexes, i)
		} else if keep != nil {
			if c := keep.Index(i.Name); c != nil && c.Def == i.Def {
				out.Indexes = append(out.Indexes, i)
			}
		}
	}
	return &out
}

func diffTable(ct, dt *schemycro.Table) []schemycro.Change {
	var out []schemycro.Change
	add := func(k schemycro.ChangeKind, object, from, to string) {
		out = append(out, schemycro.Change{Kind: k, Table: dt.Name, Object: object, From: from, To: to})
	}
	if ct.Options != dt.Options {
		add(schemycro.ChangeTableOptions, "", ct.Options, dt.Options)
	}
	for _, cc := range ct.Columns {
		if dt.Column(cc.Name) == nil {
			add(schemycro.DropColumn, cc.Name, "", "")
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			if dc.NotNull && dc.Default == "" && dc.Generated == "" && dc.Identity == "" {
				add(schemycro.AddNotNullColumn, dc.Name, "", "")
			} else {
				add(schemycro.AddColumn, dc.Name, "", "")
			}
			continue
		}
		if cc.Generated != dc.Generated || cc.GeneratedStored != dc.GeneratedStored {
			add(schemycro.ChangeColumnGenerated, dc.Name, generated(cc), generated(dc))
			continue
		}
		if cc.Type != dc.Type {
			add(schemycro.ChangeColumnType, dc.Name, cc.Type, dc.Type)
		}
		if cc.Collation != dc.Collation {
			add(schemycro.ChangeColumnCollation, dc.Name, cc.Collation, dc.Collation)
		}
		switch {
		case !cc.NotNull && dc.NotNull:
			add(schemycro.SetColumnNotNull, dc.Name, "", "")
		case cc.NotNull && !dc.NotNull:
			add(schemycro.DropColumnNotNull, dc.Name, "", "")
		}
		if cc.Default != dc.Default {
			add(schemycro.ChangeColumnDefault, dc.Name, cc.Default, dc.Default)
		}
		switch from, to := identity(cc), identity(dc); {
		case from == to:
		case from == "":
			add(schemycro.AddIdentity, dc.Name, from, to)
		case to == "":
			add(schemycro.DropIdentity, dc.Name, from, to)
		default:
			add(schemycro.ChangeIdentity, dc.Name, from, to)
		}
		if cc.Def != dc.Def {
			add(schemycro.ChangeColumn, dc.Name, cc.Def, dc.Def)
		}
		if from, to := columnOptions(cc), columnOptions(dc); from != to {
			add(schemycro.ChangeColumnOptions, dc.Name, from, to)
		}
	}
	for _, c := range ct.Constraints {
		if d := dt.Constraint(c.Key()); d == nil || d.Kind != c.Kind {
			add(constraintKinds[c.Kind][1], constraintObject(c), c.Def, "")
		}
	}
	for _, d := range dt.Constraints {
		switch c := ct.Constraint(d.Key()); {
		case c == nil || c.Kind != d.Kind:
			add(constraintKinds[d.Kind][0], constraintObject(d), "", d.Def)
		case c.Def != d.Def || c.Column != d.Column || c.References != d.References:
			add(constraintKinds[d.Kind][2], constraintObject(d), c.Def, d.Def)
		}
	}
	out = append(out, diffIndexes(dt.Name, ct.Indexes, dt.Indexes)...)
	out = append(out, diffStatistics(dt.Name, ct.Statistics, dt.Statistics)...)
	if rs := rowSecurity(ct); rs != rowSecurity(dt) {
		out = append(out, schemycro.Change{Kind: schemycro.ChangeRowSecurity, Table: dt.Name, From: rs, To: rowSecurity(dt)})
	}
	out = append(out, diffPolicies(dt.Name, ct.Policies, dt.Policies)...)
	out = append(out, diffRules(dt.Name, ct.Rules, dt.Rules)...)
	return append(out, diffTriggers(dt.Name, ct.Triggers, dt.Triggers)...)
}

// rowSecurity describes the row-level security of t: "disabled", "enabled", or with ", forced".
func rowSecurity(t *schemycro.Table) string {
	s := "disabled"
	if t.RowSecurity {
		s = "enabled"
	}
	if t.ForceRowSecurity {
		s += ", forced"
	}
	return s
}

// diffPolicies lists the changes between the policies of the table named on.
func diffPolicies(on string, current, desired []*schemycro.Policy) []schemycro.Change {
	find := func(ps []*schemycro.Policy, name string) *schemycro.Policy {
		for _, p := range ps {
			if p.Name == name {
				return p
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropPolicy, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddPolicy, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangePolicy, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffStatistics lists the changes between the extended statistics objects of the table named
// on.
func diffStatistics(on string, current, desired []*schemycro.Statistics) []schemycro.Change {
	find := func(ss []*schemycro.Statistics, name string) *schemycro.Statistics {
		for _, s := range ss {
			if s.Name == name {
				return s
			}
		}
		return nil
	}
	describe := func(s *schemycro.Statistics) string {
		if s.Target == "" {
			return s.Def
		}
		return s.Def + " statistics " + s.Target
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropStatistics, Table: on, Object: c.Name, From: describe(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddStatistics, Table: on, Object: d.Name, To: describe(d)})
		case describe(c) != describe(d):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeStatistics, Table: on, Object: d.Name, From: describe(c), To: describe(d)})
		}
	}
	return out
}

// diffIndexes lists the changes between the indexes of the table or materialized view named on.
func diffIndexes(on string, current, desired []*schemycro.Index) []schemycro.Change {
	var out []schemycro.Change
	add := func(k schemycro.ChangeKind, object, from, to string) {
		out = append(out, schemycro.Change{Kind: k, Table: on, Object: object, From: from, To: to})
	}
	for _, i := range current {
		if index(desired, i.Name) == nil {
			add(schemycro.DropIndex, i.Name, i.Def, "")
		}
	}
	for _, d := range desired {
		i := index(current, d.Name)
		switch {
		case i == nil && d.Unique:
			add(schemycro.AddUniqueIndex, d.Name, "", d.Def)
		case i == nil:
			add(schemycro.AddIndex, d.Name, "", d.Def)
		case i.Def == d.Def && i.Unique == d.Unique && !i.Invalid:
		case d.Unique:
			add(schemycro.ChangeUniqueIndex, d.Name, i.Def, d.Def)
		default:
			add(schemycro.ChangeIndex, d.Name, i.Def, d.Def)
		}
	}
	return out
}

// diffTriggers lists the changes between the triggers of the table or view named on.
// diffOperators lists the changes between the operators, the operator classes and the operator
// families of the schemas. A change's Table is the operator's name and operand types, or the
// class's or family's name and method.
func diffOperators(current, desired *schemycro.Schema) []schemycro.Change {
	type keyed struct{ key, def string }
	diff := func(kinds [3]schemycro.ChangeKind, current, desired []keyed) []schemycro.Change {
		find := func(ks []keyed, key string) *keyed {
			for i := range ks {
				if ks[i].key == key {
					return &ks[i]
				}
			}
			return nil
		}
		var out []schemycro.Change
		for _, c := range current {
			if find(desired, c.key) == nil {
				out = append(out, schemycro.Change{Kind: kinds[1], Table: c.key, From: c.def})
			}
		}
		for _, d := range desired {
			switch c := find(current, d.key); {
			case c == nil:
				out = append(out, schemycro.Change{Kind: kinds[0], Table: d.key, To: d.def})
			case c.def != d.def:
				out = append(out, schemycro.Change{Kind: kinds[2], Table: d.key, From: c.def, To: d.def})
			}
		}
		return out
	}
	operators := func(s *schemycro.Schema) []keyed {
		var out []keyed
		for _, o := range s.Operators {
			out = append(out, keyed{o.Name + "(" + o.Left + ", " + o.Right + ")", o.Def})
		}
		return out
	}
	classes := func(s *schemycro.Schema) []keyed {
		var out []keyed
		for _, c := range s.OperatorClasses {
			out = append(out, keyed{c.Name + " USING " + c.Method, c.Def})
		}
		return out
	}
	families := func(s *schemycro.Schema) []keyed {
		var out []keyed
		for _, f := range s.OperatorFamilies {
			out = append(out, keyed{f.Name + " USING " + f.Method, f.Def})
		}
		return out
	}
	// A family's name and method are all its definition: it never changes.
	out := diff([3]schemycro.ChangeKind{schemycro.AddOperatorFamily, schemycro.DropOperatorFamily, ""}, families(current), families(desired))
	out = append(out, diff([3]schemycro.ChangeKind{schemycro.AddOperator, schemycro.DropOperator, schemycro.ChangeOperator}, operators(current), operators(desired))...)
	return append(out, diff([3]schemycro.ChangeKind{schemycro.AddOperatorClass, schemycro.DropOperatorClass, schemycro.ChangeOperatorClass}, classes(current), classes(desired))...)
}

// diffConversions lists the changes between the conversions of the schemas. A change's Table is
// the conversion's name.
func diffConversions(current, desired []*schemycro.Conversion) []schemycro.Change {
	find := func(cs []*schemycro.Conversion, name string) *schemycro.Conversion {
		for _, c := range cs {
			if c.Name == name {
				return c
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropConversion, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddConversion, Table: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeConversion, Table: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffTextSearch lists the changes between the text search dictionaries and configurations of
// the schemas. A change's Table is the dictionary's or configuration's name.
func diffTextSearch(current, desired *schemycro.Schema) []schemycro.Change {
	type named struct{ name, def string }
	diff := func(kinds [3]schemycro.ChangeKind, current, desired []named) []schemycro.Change {
		var out []schemycro.Change
		find := func(ns []named, name string) *named {
			for i := range ns {
				if ns[i].name == name {
					return &ns[i]
				}
			}
			return nil
		}
		for _, c := range current {
			if find(desired, c.name) == nil {
				out = append(out, schemycro.Change{Kind: kinds[1], Table: c.name, From: c.def})
			}
		}
		for _, d := range desired {
			switch c := find(current, d.name); {
			case c == nil:
				out = append(out, schemycro.Change{Kind: kinds[0], Table: d.name, To: d.def})
			case c.def != d.def:
				out = append(out, schemycro.Change{Kind: kinds[2], Table: d.name, From: c.def, To: d.def})
			}
		}
		return out
	}
	dictionaries := func(s *schemycro.Schema) []named {
		var out []named
		for _, d := range s.TextSearchDictionaries {
			out = append(out, named{d.Name, d.Def})
		}
		return out
	}
	configurations := func(s *schemycro.Schema) []named {
		var out []named
		for _, c := range s.TextSearchConfigurations {
			out = append(out, named{c.Name, strings.Join(append([]string{c.Def}, c.Mappings...), ";\n")})
		}
		return out
	}
	out := diff([3]schemycro.ChangeKind{schemycro.AddTextSearchDictionary, schemycro.DropTextSearchDictionary, schemycro.ChangeTextSearchDictionary},
		dictionaries(current), dictionaries(desired))
	return append(out, diff([3]schemycro.ChangeKind{schemycro.AddTextSearchConfiguration, schemycro.DropTextSearchConfiguration, schemycro.ChangeTextSearchConfiguration},
		configurations(current), configurations(desired))...)
}

// diffSequences lists the changes between the sequences of the schemas. A change's Table is the
// sequence's name.
func diffSequences(current, desired []*schemycro.Sequence) []schemycro.Change {
	find := func(ss []*schemycro.Sequence, name string) *schemycro.Sequence {
		for _, s := range ss {
			if s.Name == name {
				return s
			}
		}
		return nil
	}
	def := func(s *schemycro.Sequence) string {
		if s.OwnedBy.Relation == "" {
			return s.Def
		}
		return s.Def + " OWNED BY " + s.OwnedBy.Relation + "." + s.OwnedBy.Column
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropSequence, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddSequence, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeSequence, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffRanges lists the changes between the range types of the schemas. A change's Table is the
// range type's name. A range type changes when its definition or that of its canonical function
// does.
func diffRanges(current, desired []*schemycro.RangeType) []schemycro.Change {
	def := func(r *schemycro.RangeType) string {
		if r.Canonical == nil {
			return r.Def
		}
		return r.Canonical.Def + ";\n" + r.Def
	}
	find := func(rs []*schemycro.RangeType, name string) *schemycro.RangeType {
		for _, r := range rs {
			if r.Name == name {
				return r
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropRange, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddRange, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeRange, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffEnums lists the changes between the enum types of the schemas. A change's Table is the
// enum type's name. When the labels of the current type are all kept, in their order, each label
// that comes is one AddEnumValue whose Object is the label; otherwise the type changes as a whole.
func diffEnums(current, desired []*schemycro.EnumType) []schemycro.Change {
	find := func(es []*schemycro.EnumType, name string) *schemycro.EnumType {
		for _, e := range es {
			if e.Name == name {
				return e
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropEnum, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		switch {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddEnum, Table: d.Name, To: d.Def})
		case slices.Equal(keptLabels(c.Labels, d.Labels), c.Labels):
			for _, l := range d.Labels {
				if !slices.Contains(c.Labels, l) {
					out = append(out, schemycro.Change{Kind: schemycro.AddEnumValue, Table: d.Name, Object: l, To: l})
				}
			}
		default:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeEnum, Table: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// keptLabels returns the labels of desired that are also in current, in the order of desired.
// An enum type whose keptLabels equal its current labels only gains labels.
func keptLabels(current, desired []string) []string {
	var out []string
	for _, l := range desired {
		if slices.Contains(current, l) {
			out = append(out, l)
		}
	}
	return out
}

// diffBaseTypes lists the changes between the base types of the schemas. A change's Table is the
// type's name. A base type changes when its definition or that of one of its support functions
// does.
func diffBaseTypes(current, desired []*schemycro.BaseType) []schemycro.Change {
	find := func(bs []*schemycro.BaseType, name string) *schemycro.BaseType {
		for _, b := range bs {
			if b.Name == name {
				return b
			}
		}
		return nil
	}
	def := func(b *schemycro.BaseType) string {
		var defs []string
		for _, f := range b.Support {
			defs = append(defs, f.Def)
		}
		return strings.Join(append(defs, b.Def), ";\n")
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropBaseType, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddBaseType, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, schemycro.Change{Kind: schemycro.ChangeBaseType, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffTypes lists the changes between the composite types of the schemas. A change's Table is the
// type's name, and Object the attribute's. The order of the attributes is not compared.
func diffTypes(current, desired []*schemycro.CompositeType) []schemycro.Change {
	find := func(ts []*schemycro.CompositeType, name string) *schemycro.CompositeType {
		for _, t := range ts {
			if t.Name == name {
				return t
			}
		}
		return nil
	}
	attribute := func(a *schemycro.Column) string {
		if a.Collation == "" {
			return a.Type
		}
		return a.Type + " collate " + a.Collation
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropType, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		if c == nil {
			out = append(out, schemycro.Change{Kind: schemycro.AddType, Table: d.Name, To: d.Def})
			continue
		}
		cur := &schemycro.Table{Columns: c.Attributes}
		des := &schemycro.Table{Columns: d.Attributes}
		for _, a := range c.Attributes {
			if des.Column(a.Name) == nil {
				out = append(out, schemycro.Change{Kind: schemycro.DropTypeAttribute, Table: d.Name, Object: a.Name, From: attribute(a)})
			}
		}
		for _, a := range d.Attributes {
			switch ca := cur.Column(a.Name); {
			case ca == nil:
				out = append(out, schemycro.Change{Kind: schemycro.AddTypeAttribute, Table: d.Name, Object: a.Name, To: attribute(a)})
			case attribute(ca) != attribute(a):
				out = append(out, schemycro.Change{Kind: schemycro.ChangeTypeAttribute, Table: d.Name, Object: a.Name, From: attribute(ca), To: attribute(a)})
			}
		}
	}
	return out
}

// diffDomains lists the changes between the domains of the schemas. A change's Table is the
// domain's name, and Object the name of its check.
func diffDomains(current, desired []*schemycro.Domain) []schemycro.Change {
	find := func(ds []*schemycro.Domain, name string) *schemycro.Domain {
		for _, d := range ds {
			if d.Name == name {
				return d
			}
		}
		return nil
	}
	check := func(ks []*schemycro.Constraint, name string) *schemycro.Constraint {
		for _, k := range ks {
			if k.Name == name {
				return k
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropDomain, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		if c == nil {
			out = append(out, schemycro.Change{Kind: schemycro.AddDomain, Table: d.Name, To: d.Def})
			continue
		}
		add := func(kind schemycro.ChangeKind, object, from, to string) {
			if from != to {
				out = append(out, schemycro.Change{Kind: kind, Table: d.Name, Object: object, From: from, To: to})
			}
		}
		add(schemycro.ChangeDomainType, "", c.Type, d.Type)
		add(schemycro.ChangeDomainCollation, "", c.Collation, d.Collation)
		add(schemycro.ChangeDomainDefault, "", c.Default, d.Default)
		switch {
		case d.NotNull && !c.NotNull:
			out = append(out, schemycro.Change{Kind: schemycro.SetDomainNotNull, Table: d.Name})
		case c.NotNull && !d.NotNull:
			out = append(out, schemycro.Change{Kind: schemycro.DropDomainNotNull, Table: d.Name})
		}
		for _, k := range c.Checks {
			if check(d.Checks, k.Name) == nil {
				out = append(out, schemycro.Change{Kind: schemycro.DropDomainCheck, Table: d.Name, Object: k.Name, From: k.Def})
			}
		}
		for _, k := range d.Checks {
			switch ck := check(c.Checks, k.Name); {
			case ck == nil:
				out = append(out, schemycro.Change{Kind: schemycro.AddDomainCheck, Table: d.Name, Object: k.Name, To: k.Def})
			case ck.Def != k.Def:
				out = append(out, schemycro.Change{Kind: schemycro.ChangeDomainCheck, Table: d.Name, Object: k.Name, From: ck.Def, To: k.Def})
			}
		}
	}
	return out
}

// diffCollations lists the changes between the collations of the schema.
func diffCollations(current, desired []*schemycro.Collation) []schemycro.Change {
	find := func(cs []*schemycro.Collation, name string) *schemycro.Collation {
		for _, c := range cs {
			if c.Name == name {
				return c
			}
		}
		return nil
	}
	var out []schemycro.Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropCollation, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddCollation, Table: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeCollation, Table: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffRules lists the changes between the rules of the table or view named on.
func diffRules(on string, current, desired []*schemycro.Rule) []schemycro.Change {
	var out []schemycro.Change
	for _, c := range current {
		if findRule(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropRule, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := findRule(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddRule, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeRule, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

func diffTriggers(on string, current, desired []*schemycro.Trigger) []schemycro.Change {
	var out []schemycro.Change
	for _, c := range current {
		if trigger(desired, c.Name) == nil {
			out = append(out, schemycro.Change{Kind: schemycro.DropTrigger, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := trigger(current, d.Name); {
		case c == nil:
			out = append(out, schemycro.Change{Kind: schemycro.AddTrigger, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeTrigger, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		case c.Enabled != d.Enabled:
			out = append(out, schemycro.Change{Kind: schemycro.ChangeTriggerEnabled, Table: on, Object: d.Name, From: c.Enabled, To: d.Enabled})
		}
	}
	return out
}

func constraintObject(c *schemycro.Constraint) string {
	if c.Name != "" {
		return c.Name
	}
	return c.Column
}

// identity describes the identity of a column with the options of its sequence, or is empty.
func identity(c *schemycro.Column) string {
	if c.Identity == "" {
		return ""
	}
	return "generated " + strings.ToLower(c.Identity) + " as identity (" + c.IdentityOptions + ")"
}

// columnOptions describes a column's storage, compression, statistics target and options.
func columnOptions(c *schemycro.Column) string {
	var out []string
	for _, o := range [][2]string{{"storage", c.Storage}, {"compression", c.Compression}, {"statistics", c.Statistics}} {
		if o[1] != "" {
			out = append(out, o[0]+" "+o[1])
		}
	}
	return strings.Join(append(out, c.Parameters...), ", ")
}

func generated(c *schemycro.Column) string {
	switch {
	case c.Generated == "":
		return ""
	case c.GeneratedStored:
		return c.Generated + " stored"
	default:
		return c.Generated + " virtual"
	}
}

// viewDef describes a view by its query and its options.
func viewDef(v *schemycro.View) string {
	if v.Options == "" {
		return v.Def
	}
	return v.Def + " with (" + v.Options + ")"
}

// findRule returns the rule of rules named name, or nil.
func findRule(rules []*schemycro.Rule, name string) *schemycro.Rule {
	return find(rules, func(r *schemycro.Rule) bool { return r.Name == name })
}

// index returns the index of indexes named name, or nil.
func index(indexes []*schemycro.Index, name string) *schemycro.Index {
	return find(indexes, func(i *schemycro.Index) bool { return i.Name == name })
}

// trigger returns the trigger of triggers named name, or nil.
func trigger(triggers []*schemycro.Trigger, name string) *schemycro.Trigger {
	return find(triggers, func(t *schemycro.Trigger) bool { return t.Name == name })
}

// find returns the first element of s for which match is true, or nil.
func find[T any](s []*T, match func(*T) bool) *T {
	if i := slices.IndexFunc(s, match); i >= 0 {
		return s[i]
	}
	return nil
}

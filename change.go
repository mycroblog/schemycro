// SPDX-License-Identifier: MIT

package schemycro

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// ChangeKind classifies a change. The kinds are fine enough to decide whether a change can lose
// data or fail on existing rows without reading the SQL of the plan.
//
// A minor version may add kinds, for objects it starts to handle or for changes it starts to
// tell apart; only a major version renames a kind, removes one, or changes what it means. A
// caller that decides by kind treats a kind it does not know as one that can lose data.
type ChangeKind string

// The kinds of change.
const (
	// AddTable adds a table, with its columns, constraints, and indexes.
	AddTable ChangeKind = "add table"
	// DropTable drops a table and its rows.
	DropTable ChangeKind = "drop table"
	// ChangeTableOptions changes a table's options: SQLite's STRICT and WITHOUT ROWID, and
	// PostgreSQL's logging, storage parameters and replica identity.
	ChangeTableOptions ChangeKind = "change table options"

	// AddColumn adds a column that is nullable, has a default, or is generated.
	AddColumn ChangeKind = "add column"
	// AddNotNullColumn adds a NOT NULL column without a default, a generation or an identity,
	// which fails on a table with rows.
	AddNotNullColumn ChangeKind = "add not null column without default"
	// DropColumn drops a column and its values.
	DropColumn ChangeKind = "drop column"
	// ChangeColumnType changes the type of a column.
	ChangeColumnType ChangeKind = "change column type"
	// SetColumnNotNull makes a column NOT NULL.
	SetColumnNotNull ChangeKind = "set column not null"
	// DropColumnNotNull makes a column nullable.
	DropColumnNotNull ChangeKind = "drop column not null"
	// ChangeColumnDefault sets, changes, or removes the default of a column.
	ChangeColumnDefault ChangeKind = "change column default"
	// ChangeColumnCollation changes the collation of a column.
	ChangeColumnCollation ChangeKind = "change column collation"
	// ChangeColumnGenerated changes whether a column is generated, its expression, or whether
	// it is stored.
	ChangeColumnGenerated ChangeKind = "change generated column"
	// AddIdentity makes a column an identity column; its sequence starts after the greatest of
	// its values.
	AddIdentity ChangeKind = "add identity"
	// DropIdentity makes an identity column an ordinary one, keeping its values.
	DropIdentity ChangeKind = "drop identity"
	// ChangeIdentity changes whether an identity column is generated always or by default, or
	// the options of its sequence, whose current value is kept.
	ChangeIdentity ChangeKind = "change identity"
	// ChangeColumn changes the clauses of a SQLite column definition that no other kind
	// describes (Column.Def), such as a conflict clause.
	ChangeColumn ChangeKind = "change column definition"
	// ChangeColumnOptions changes the storage, compression, statistics target or options of a
	// PostgreSQL column of a table or a materialized view.
	ChangeColumnOptions ChangeKind = "change column options"

	// AddPrimaryKey adds a primary key.
	AddPrimaryKey ChangeKind = "add primary key"
	// DropPrimaryKey drops a primary key.
	DropPrimaryKey ChangeKind = "drop primary key"
	// ChangePrimaryKey changes a primary key.
	ChangePrimaryKey ChangeKind = "change primary key"
	// AddUnique adds a unique constraint.
	AddUnique ChangeKind = "add unique constraint"
	// DropUnique drops a unique constraint.
	DropUnique ChangeKind = "drop unique constraint"
	// ChangeUnique changes a unique constraint.
	ChangeUnique ChangeKind = "change unique constraint"
	// AddCheck adds a CHECK constraint.
	AddCheck ChangeKind = "add check"
	// DropCheck drops a CHECK constraint.
	DropCheck ChangeKind = "drop check"
	// ChangeCheck changes the expression of a CHECK constraint.
	ChangeCheck ChangeKind = "change check"
	// AddExclusion adds an exclusion constraint, which fails on rows that conflict.
	AddExclusion ChangeKind = "add exclusion constraint"
	// DropExclusion drops an exclusion constraint.
	DropExclusion ChangeKind = "drop exclusion constraint"
	// ChangeExclusion changes an exclusion constraint, which fails on rows that conflict.
	ChangeExclusion ChangeKind = "change exclusion constraint"
	// AddForeignKey adds a foreign key.
	AddForeignKey ChangeKind = "add foreign key"
	// DropForeignKey drops a foreign key.
	DropForeignKey ChangeKind = "drop foreign key"
	// ChangeForeignKey changes a foreign key.
	ChangeForeignKey ChangeKind = "change foreign key"

	// AddIndex adds an index that is not unique.
	AddIndex ChangeKind = "add index"
	// AddUniqueIndex adds a unique index, which fails on rows that repeat its key.
	AddUniqueIndex ChangeKind = "add unique index"
	// DropIndex drops an index.
	DropIndex ChangeKind = "drop index"
	// ChangeIndex changes an index into one that is not unique.
	ChangeIndex ChangeKind = "change index"
	// ChangeUniqueIndex changes an index into a unique one, which fails on rows that repeat its
	// new key.
	ChangeUniqueIndex ChangeKind = "change unique index"

	// AddVirtualTable adds a SQLite virtual table.
	AddVirtualTable ChangeKind = "add virtual table"
	// DropVirtualTable drops a SQLite virtual table, with its rows.
	DropVirtualTable ChangeKind = "drop virtual table"
	// ChangeVirtualTable changes the module or the arguments of a SQLite virtual table, which
	// is dropped, with its rows, and created again.
	ChangeVirtualTable ChangeKind = "change virtual table"

	// AddView adds a view.
	AddView ChangeKind = "add view"
	// DropView drops a view.
	DropView ChangeKind = "drop view"
	// ChangeView changes the query or the options of a view.
	ChangeView ChangeKind = "change view"

	// AddMaterializedView adds a materialized view, and computes its rows.
	AddMaterializedView ChangeKind = "add materialized view"
	// DropMaterializedView drops a materialized view.
	DropMaterializedView ChangeKind = "drop materialized view"
	// ChangeMaterializedView changes the query or the options of a materialized view, which
	// creates it again and computes its rows again.
	ChangeMaterializedView ChangeKind = "change materialized view"

	// AddStatistics adds an extended statistics object to a table.
	AddStatistics ChangeKind = "add statistics"
	// DropStatistics drops an extended statistics object.
	DropStatistics ChangeKind = "drop statistics"
	// ChangeStatistics changes the definition or the statistics target of an extended
	// statistics object.
	ChangeStatistics ChangeKind = "change statistics"

	// ChangeRowSecurity enables, disables, forces or stops forcing row-level security on a
	// table, which changes the rows that queries see.
	ChangeRowSecurity ChangeKind = "change row-level security"
	// AddPolicy adds a row-level security policy to a table.
	AddPolicy ChangeKind = "add policy"
	// DropPolicy drops a row-level security policy.
	DropPolicy ChangeKind = "drop policy"
	// ChangePolicy changes a row-level security policy.
	ChangePolicy ChangeKind = "change policy"

	// AddCollation adds a collation to the schema.
	AddCollation ChangeKind = "add collation"
	// DropCollation drops a collation.
	DropCollation ChangeKind = "drop collation"
	// ChangeCollation changes the definition of a collation, which changes the order and the
	// equality of the values that use it: the indexes, constraints and views that use it are
	// built again.
	ChangeCollation ChangeKind = "change collation"

	// AddOperator adds an operator.
	AddOperator ChangeKind = "add operator"
	// DropOperator drops an operator.
	DropOperator ChangeKind = "drop operator"
	// ChangeOperator changes an operator, which is dropped and created with what uses it.
	ChangeOperator ChangeKind = "change operator"
	// AddOperatorClass adds an operator class.
	AddOperatorClass ChangeKind = "add operator class"
	// DropOperatorClass drops an operator class.
	DropOperatorClass ChangeKind = "drop operator class"
	// ChangeOperatorClass changes an operator class, which is dropped and created with the
	// indexes that use it.
	ChangeOperatorClass ChangeKind = "change operator class"
	// AddOperatorFamily adds an operator family.
	AddOperatorFamily ChangeKind = "add operator family"
	// DropOperatorFamily drops an operator family.
	DropOperatorFamily ChangeKind = "drop operator family"

	// AddTextSearchDictionary adds a text search dictionary.
	AddTextSearchDictionary ChangeKind = "add text search dictionary"
	// DropTextSearchDictionary drops a text search dictionary.
	DropTextSearchDictionary ChangeKind = "drop text search dictionary"
	// ChangeTextSearchDictionary changes a text search dictionary, which changes what the
	// configurations that use it make of a text: the indexes and the stored generated columns
	// that use them are built again.
	ChangeTextSearchDictionary ChangeKind = "change text search dictionary"
	// AddTextSearchConfiguration adds a text search configuration.
	AddTextSearchConfiguration ChangeKind = "add text search configuration"
	// DropTextSearchConfiguration drops a text search configuration.
	DropTextSearchConfiguration ChangeKind = "drop text search configuration"
	// ChangeTextSearchConfiguration changes a text search configuration: the indexes and the
	// stored generated columns that use it are built again.
	ChangeTextSearchConfiguration ChangeKind = "change text search configuration"

	// AddDomain adds a domain.
	AddDomain ChangeKind = "add domain"
	// DropDomain drops a domain.
	DropDomain ChangeKind = "drop domain"
	// ChangeDomainType changes the base type of a domain, which is dropped and created again with
	// its columns cast to the old base type and back, and what uses it.
	ChangeDomainType ChangeKind = "change domain type"
	// ChangeDomainCollation changes the collation of a domain, planned as ChangeDomainType is.
	ChangeDomainCollation ChangeKind = "change domain collation"
	// ChangeDomainDefault changes the default of a domain.
	ChangeDomainDefault ChangeKind = "change domain default"
	// SetDomainNotNull makes a domain NOT NULL, which fails on null values of its columns.
	SetDomainNotNull ChangeKind = "set domain not null"
	// DropDomainNotNull lets a domain be null.
	DropDomainNotNull ChangeKind = "drop domain not null"
	// AddDomainCheck adds a check to a domain, which fails on values of its columns that break it.
	AddDomainCheck ChangeKind = "add domain check"
	// DropDomainCheck drops a check of a domain.
	DropDomainCheck ChangeKind = "drop domain check"
	// ChangeDomainCheck changes a check of a domain, which fails on values of its columns that
	// break it.
	ChangeDomainCheck ChangeKind = "change domain check"

	// AddType adds a composite type.
	AddType ChangeKind = "add type"
	// DropType drops a composite type.
	DropType ChangeKind = "drop type"
	// AddTypeAttribute adds an attribute to a composite type; the values of its columns get it
	// null.
	AddTypeAttribute ChangeKind = "add type attribute"
	// DropTypeAttribute drops an attribute of a composite type, and its values in its columns.
	DropTypeAttribute ChangeKind = "drop type attribute"
	// ChangeTypeAttribute changes the type or the collation of an attribute of a composite type;
	// the values of its columns are cast, which can fail.
	ChangeTypeAttribute ChangeKind = "change type attribute"

	// AddRange adds a range type.
	AddRange ChangeKind = "add range"
	// DropRange drops a range type.
	DropRange ChangeKind = "drop range"
	// ChangeRange changes the definition of a range type; the plan drops it and creates it again,
	// and casts the values of its columns to text and back, which can fail.
	ChangeRange ChangeKind = "change range"

	// AddEnum adds an enum type.
	AddEnum ChangeKind = "add enum"
	// DropEnum drops an enum type.
	DropEnum ChangeKind = "drop enum"
	// AddEnumValue adds a label to an enum type, which keeps its other labels in their order.
	AddEnumValue ChangeKind = "add enum value"
	// ChangeEnum drops labels of an enum type or changes their order; the plan drops it and
	// creates it again, and casts the values of its columns to text and back, which fails if a
	// value holds a label that goes.
	ChangeEnum ChangeKind = "change enum"

	// AddBaseType adds a base type or a shell type.
	AddBaseType ChangeKind = "add base type"
	// DropBaseType drops a base type or a shell type.
	DropBaseType ChangeKind = "drop base type"
	// ChangeBaseType changes a base type or its support functions. The plan changes in place what
	// ALTER TYPE can; otherwise it drops the type and creates it again, and casts the values of
	// its columns to text and back, which can fail.
	ChangeBaseType ChangeKind = "change base type"

	// AddConversion adds a conversion.
	AddConversion ChangeKind = "add conversion"
	// DropConversion drops a conversion.
	DropConversion ChangeKind = "drop conversion"
	// ChangeConversion changes a conversion; the plan drops it and creates it again.
	ChangeConversion ChangeKind = "change conversion"

	// AttachPartition makes a table a partition of a partitioned table, or gives a partition
	// another bound or parent (after DetachPartition); To is the partitioned table and the
	// bound. PostgreSQL checks that the table's rows fit the bound.
	AttachPartition ChangeKind = "attach partition"
	// DetachPartition makes a partition a table of its own, keeping its rows, or detaches it to
	// attach it again (see AttachPartition); From is the partitioned table and the bound.
	DetachPartition ChangeKind = "detach partition"

	// AddSequence adds a sequence.
	AddSequence ChangeKind = "add sequence"
	// DropSequence drops a sequence.
	DropSequence ChangeKind = "drop sequence"
	// ChangeSequence changes the options or the owner of a sequence; its current value is kept.
	ChangeSequence ChangeKind = "change sequence"

	// ChangeComment sets, changes or removes the comment of an object (see Change.Object).
	ChangeComment ChangeKind = "change comment"
	// ChangePrivileges grants or revokes privileges on a table, a column, a view, a sequence, a
	// function or a type (see Change.Object).
	ChangePrivileges ChangeKind = "change privileges"

	// AddRule adds a rule to a table or a view.
	AddRule ChangeKind = "add rule"
	// DropRule drops a rule.
	DropRule ChangeKind = "drop rule"
	// ChangeRule changes a rule.
	ChangeRule ChangeKind = "change rule"

	// AddTrigger adds a trigger to a table or a view.
	AddTrigger ChangeKind = "add trigger"
	// DropTrigger drops a trigger.
	DropTrigger ChangeKind = "drop trigger"
	// ChangeTrigger changes the definition of a trigger.
	ChangeTrigger ChangeKind = "change trigger"
	// ChangeTriggerEnabled changes when a PostgreSQL trigger fires: enables or disables it.
	ChangeTriggerEnabled ChangeKind = "change trigger enabled"

	// AddFunction adds a function or a procedure.
	AddFunction ChangeKind = "add function"
	// DropFunction drops a function or a procedure.
	DropFunction ChangeKind = "drop function"
	// ChangeFunction changes the definition of a function or a procedure.
	ChangeFunction ChangeKind = "change function"
)

var constraintKinds = map[ConstraintKind][3]ChangeKind{
	PrimaryKey: {AddPrimaryKey, DropPrimaryKey, ChangePrimaryKey},
	Unique:     {AddUnique, DropUnique, ChangeUnique},
	Check:      {AddCheck, DropCheck, ChangeCheck},
	ForeignKey: {AddForeignKey, DropForeignKey, ChangeForeignKey},
	Exclusion:  {AddExclusion, DropExclusion, ChangeExclusion},
}

// Change is one difference between the current and the desired schema.
type Change struct {
	Kind ChangeKind
	// Table is the table, the view or the materialized view the change is about, the
	// signature of the function (see Function.Signature), the name of the collation, of the
	// domain, of the composite type, of the range type, of the enum type, of the base type, of
	// the conversion, of the sequence, of the text search dictionary or configuration, or that of the operator, class or
	// family (see diffOperators).
	Table string
	// Object is the column, constraint, index, statistics object, policy, rule, trigger, or label
	// of an enum type the change is about: a constraint's name, or the column of an unnamed
	// SQLite column constraint. It is empty for a change of the table itself and for an unnamed
	// SQLite table constraint. For ChangeComment and ChangePrivileges, it names the object and
	// its kind, such as "table t", "column t.c", "constraint t.k", "index i", "trigger t.x", or
	// the signature of a function, a domain or another object that has one (see
	// Function.Signature).
	Object string
	// From and To are the current and the desired value of what changes, where it has one: a
	// type, a default, an expression, or the definition of a constraint, an index, a view, a
	// trigger, or a function. They are written as the database gives them back, which may
	// change from one version of the database or of the library to the next: they are for
	// people to read, not for callers to parse.
	From string
	To   string
}

// String describes the change in one line.
func (c Change) String() string {
	s := string(c.Kind) + " " + c.Table
	if c.Object != "" {
		s += "." + c.Object
	}
	if c.From != "" || c.To != "" {
		s += fmt.Sprintf(": %q -> %q", c.From, c.To)
	}
	return s
}

// Destructive reports whether the change loses data by itself: it drops a table, a column, an
// attribute of a composite type, or a virtual table, or creates a virtual table again.
func (c Change) Destructive() bool {
	return c.Kind == DropTable || c.Kind == DropColumn || c.Kind == DropTypeAttribute ||
		c.Kind == DropVirtualTable || c.Kind == ChangeVirtualTable
}

// SortChanges sorts changes by table, then by object, then by kind, from, and to, so that a
// diff lists them in the same order whatever the order of the catalog.
func SortChanges(changes []Change) {
	slices.SortStableFunc(changes, func(a, b Change) int {
		return cmp.Or(
			cmp.Compare(a.Table, b.Table),
			cmp.Compare(a.Object, b.Object),
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.From, b.From),
			cmp.Compare(a.To, b.To),
		)
	})
}

// Diff lists the changes that turn current into desired, sorted by SortChanges. Tables, views
// and columns are matched by name, functions by signature, indexes by name, and constraints by
// Constraint.Key, indexes and triggers by name within their table or view. A table that is added
// or dropped is one change, without its columns, constraints, indexes, or triggers, and so is a
// view or a materialized view. A view or a materialized view changes when its query or its
// options do, and a function or a trigger when its definition does.
func Diff(current, desired *Schema) []Change {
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
			out = append(out, Change{Kind: DropFunction, Table: cf.Signature(), From: cf.Def})
		}
	}
	for _, df := range desired.Functions {
		switch cf := current.Function(df.Signature()); {
		case cf == nil:
			out = append(out, Change{Kind: AddFunction, Table: df.Signature(), To: df.Def})
		case cf.Def != df.Def || cf.Kind != df.Kind:
			out = append(out, Change{Kind: ChangeFunction, Table: df.Signature(), From: cf.Def, To: df.Def})
		}
	}
	for _, cv := range current.VirtualTables {
		if desired.VirtualTable(cv.Name) == nil {
			out = append(out, Change{Kind: DropVirtualTable, Table: cv.Name, From: cv.Def})
		}
	}
	for _, dv := range desired.VirtualTables {
		switch cv := current.VirtualTable(dv.Name); {
		case cv == nil:
			out = append(out, Change{Kind: AddVirtualTable, Table: dv.Name, To: dv.Def})
		case cv.Def != dv.Def:
			out = append(out, Change{Kind: ChangeVirtualTable, Table: dv.Name, From: cv.Def, To: dv.Def})
		}
	}
	for _, cv := range current.Views {
		if desired.View(cv.Name) == nil {
			out = append(out, Change{Kind: DropView, Table: cv.Name, From: viewDef(cv)})
		}
	}
	for _, dv := range desired.Views {
		switch cv := current.View(dv.Name); {
		case cv == nil:
			out = append(out, Change{Kind: AddView, Table: dv.Name, To: viewDef(dv)})
		case viewDef(cv) != viewDef(dv):
			out = append(out, Change{Kind: ChangeView, Table: dv.Name, From: viewDef(cv), To: viewDef(dv)})
			out = append(out, diffRules(dv.Name, cv.Rules, dv.Rules)...)
			out = append(out, diffTriggers(dv.Name, cv.Triggers, dv.Triggers)...)
		default:
			out = append(out, diffRules(dv.Name, cv.Rules, dv.Rules)...)
			out = append(out, diffTriggers(dv.Name, cv.Triggers, dv.Triggers)...)
		}
	}
	for _, cm := range current.MaterializedViews {
		if desired.MaterializedView(cm.Name) == nil {
			out = append(out, Change{Kind: DropMaterializedView, Table: cm.Name, From: viewDef(&cm.View)})
		}
	}
	for _, dm := range desired.MaterializedViews {
		cm := current.MaterializedView(dm.Name)
		switch {
		case cm == nil:
			out = append(out, Change{Kind: AddMaterializedView, Table: dm.Name, To: viewDef(&dm.View)})
			continue
		case viewDef(&cm.View) != viewDef(&dm.View):
			out = append(out, Change{Kind: ChangeMaterializedView, Table: dm.Name, From: viewDef(&cm.View), To: viewDef(&dm.View)})
		}
		out = append(out, diffIndexes(dm.Name, cm.Indexes, dm.Indexes)...)
		cur := &Table{Columns: cm.Columns}
		for _, dc := range dm.Columns {
			if cc := cur.Column(dc.Name); cc != nil {
				if from, to := columnOptions(cc), columnOptions(dc); from != to {
					out = append(out, Change{Kind: ChangeColumnOptions, Table: dm.Name, Object: dc.Name, From: from, To: to})
				}
			}
		}
	}
	// A table that becomes partitioned, stops being partitioned or changes its partition key is
	// dropped and created again; its partitions are detached from it and attached to the new
	// one, or become tables of their own.
	for _, ct := range current.Tables {
		if dt := desired.Table(ct.Name); dt == nil || dt.PartitionBy != ct.PartitionBy {
			out = append(out, Change{Kind: DropTable, Table: ct.Name})
		}
	}
	for _, dt := range desired.Tables {
		ct := current.Table(dt.Name)
		if ct == nil || dt.PartitionBy != ct.PartitionBy {
			out = append(out, Change{Kind: AddTable, Table: dt.Name})
			continue
		}
		parent := current.Table(ct.PartitionOf)
		again := parent != nil && desired.Table(parent.Name) != nil && desired.Table(parent.Name).PartitionBy != parent.PartitionBy
		out = append(out, diffPartitions(ct, dt, again)...)
	}
	out = append(out, diffComments(current, desired)...)
	out = append(out, diffPrivileges(current, desired)...)
	SortChanges(out)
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
func diffPartitions(ct, dt *Table, again bool) []Change {
	var out []Change
	from, to := partition(ct), partition(dt)
	moves := from != to || again
	if moves && from != "" {
		out = append(out, Change{Kind: DetachPartition, Table: dt.Name, From: from})
	}
	if moves && to != "" {
		out = append(out, Change{Kind: AttachPartition, Table: dt.Name, To: to})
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
func partition(t *Table) string {
	if t.PartitionOf == "" {
		return ""
	}
	return t.PartitionOf + " " + t.PartitionBound
}

// local returns a copy of the partition t without the constraints and indexes it has from its
// partitioned table, other than its checks and those that keep has the same when keep, the
// table it is before it becomes a partition, is not nil.
func local(t, keep *Table) *Table {
	out := *t
	out.Constraints, out.Indexes = nil, nil
	for _, k := range t.Constraints {
		if !k.Inherited {
			out.Constraints = append(out.Constraints, k)
		} else if keep != nil {
			// ATTACH PARTITION needs the checks of the partitioned table on the table.
			if c := keep.Constraint(k.Key()); k.Kind == Check || c != nil && c.Kind == k.Kind && c.Def == k.Def {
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

func diffTable(ct, dt *Table) []Change {
	var out []Change
	add := func(k ChangeKind, object, from, to string) {
		out = append(out, Change{Kind: k, Table: dt.Name, Object: object, From: from, To: to})
	}
	if ct.Options != dt.Options {
		add(ChangeTableOptions, "", ct.Options, dt.Options)
	}
	for _, cc := range ct.Columns {
		if dt.Column(cc.Name) == nil {
			add(DropColumn, cc.Name, "", "")
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			if dc.NotNull && dc.Default == "" && dc.Generated == "" && dc.Identity == "" {
				add(AddNotNullColumn, dc.Name, "", "")
			} else {
				add(AddColumn, dc.Name, "", "")
			}
			continue
		}
		if cc.Generated != dc.Generated || cc.GeneratedStored != dc.GeneratedStored {
			add(ChangeColumnGenerated, dc.Name, generated(cc), generated(dc))
			continue
		}
		if cc.Type != dc.Type {
			add(ChangeColumnType, dc.Name, cc.Type, dc.Type)
		}
		if cc.Collation != dc.Collation {
			add(ChangeColumnCollation, dc.Name, cc.Collation, dc.Collation)
		}
		switch {
		case !cc.NotNull && dc.NotNull:
			add(SetColumnNotNull, dc.Name, "", "")
		case cc.NotNull && !dc.NotNull:
			add(DropColumnNotNull, dc.Name, "", "")
		}
		if cc.Default != dc.Default {
			add(ChangeColumnDefault, dc.Name, cc.Default, dc.Default)
		}
		switch from, to := identity(cc), identity(dc); {
		case from == to:
		case from == "":
			add(AddIdentity, dc.Name, from, to)
		case to == "":
			add(DropIdentity, dc.Name, from, to)
		default:
			add(ChangeIdentity, dc.Name, from, to)
		}
		if cc.Def != dc.Def {
			add(ChangeColumn, dc.Name, cc.Def, dc.Def)
		}
		if from, to := columnOptions(cc), columnOptions(dc); from != to {
			add(ChangeColumnOptions, dc.Name, from, to)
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
		out = append(out, Change{Kind: ChangeRowSecurity, Table: dt.Name, From: rs, To: rowSecurity(dt)})
	}
	out = append(out, diffPolicies(dt.Name, ct.Policies, dt.Policies)...)
	out = append(out, diffRules(dt.Name, ct.Rules, dt.Rules)...)
	return append(out, diffTriggers(dt.Name, ct.Triggers, dt.Triggers)...)
}

// rowSecurity describes the row-level security of t: "disabled", "enabled", or with ", forced".
func rowSecurity(t *Table) string {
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
func diffPolicies(on string, current, desired []*Policy) []Change {
	find := func(ps []*Policy, name string) *Policy {
		for _, p := range ps {
			if p.Name == name {
				return p
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropPolicy, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddPolicy, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, Change{Kind: ChangePolicy, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffStatistics lists the changes between the extended statistics objects of the table named
// on.
func diffStatistics(on string, current, desired []*Statistics) []Change {
	find := func(ss []*Statistics, name string) *Statistics {
		for _, s := range ss {
			if s.Name == name {
				return s
			}
		}
		return nil
	}
	describe := func(s *Statistics) string {
		if s.Target == "" {
			return s.Def
		}
		return s.Def + " statistics " + s.Target
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropStatistics, Table: on, Object: c.Name, From: describe(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddStatistics, Table: on, Object: d.Name, To: describe(d)})
		case describe(c) != describe(d):
			out = append(out, Change{Kind: ChangeStatistics, Table: on, Object: d.Name, From: describe(c), To: describe(d)})
		}
	}
	return out
}

// diffIndexes lists the changes between the indexes of the table or materialized view named on.
func diffIndexes(on string, current, desired []*Index) []Change {
	var out []Change
	add := func(k ChangeKind, object, from, to string) {
		out = append(out, Change{Kind: k, Table: on, Object: object, From: from, To: to})
	}
	for _, i := range current {
		if index(desired, i.Name) == nil {
			add(DropIndex, i.Name, i.Def, "")
		}
	}
	for _, d := range desired {
		i := index(current, d.Name)
		switch {
		case i == nil && d.Unique:
			add(AddUniqueIndex, d.Name, "", d.Def)
		case i == nil:
			add(AddIndex, d.Name, "", d.Def)
		case i.Def == d.Def && i.Unique == d.Unique && !i.Invalid:
		case d.Unique:
			add(ChangeUniqueIndex, d.Name, i.Def, d.Def)
		default:
			add(ChangeIndex, d.Name, i.Def, d.Def)
		}
	}
	return out
}

// diffTriggers lists the changes between the triggers of the table or view named on.
// diffOperators lists the changes between the operators, the operator classes and the operator
// families of the schemas. A change's Table is the operator's name and operand types, or the
// class's or family's name and method.
func diffOperators(current, desired *Schema) []Change {
	type keyed struct{ key, def string }
	diff := func(kinds [3]ChangeKind, current, desired []keyed) []Change {
		find := func(ks []keyed, key string) *keyed {
			for i := range ks {
				if ks[i].key == key {
					return &ks[i]
				}
			}
			return nil
		}
		var out []Change
		for _, c := range current {
			if find(desired, c.key) == nil {
				out = append(out, Change{Kind: kinds[1], Table: c.key, From: c.def})
			}
		}
		for _, d := range desired {
			switch c := find(current, d.key); {
			case c == nil:
				out = append(out, Change{Kind: kinds[0], Table: d.key, To: d.def})
			case c.def != d.def:
				out = append(out, Change{Kind: kinds[2], Table: d.key, From: c.def, To: d.def})
			}
		}
		return out
	}
	operators := func(s *Schema) []keyed {
		var out []keyed
		for _, o := range s.Operators {
			out = append(out, keyed{o.Name + "(" + o.Left + ", " + o.Right + ")", o.Def})
		}
		return out
	}
	classes := func(s *Schema) []keyed {
		var out []keyed
		for _, c := range s.OperatorClasses {
			out = append(out, keyed{c.Name + " USING " + c.Method, c.Def})
		}
		return out
	}
	families := func(s *Schema) []keyed {
		var out []keyed
		for _, f := range s.OperatorFamilies {
			out = append(out, keyed{f.Name + " USING " + f.Method, f.Def})
		}
		return out
	}
	// A family's name and method are all its definition: it never changes.
	out := diff([3]ChangeKind{AddOperatorFamily, DropOperatorFamily, ""}, families(current), families(desired))
	out = append(out, diff([3]ChangeKind{AddOperator, DropOperator, ChangeOperator}, operators(current), operators(desired))...)
	return append(out, diff([3]ChangeKind{AddOperatorClass, DropOperatorClass, ChangeOperatorClass}, classes(current), classes(desired))...)
}

// diffConversions lists the changes between the conversions of the schemas. A change's Table is
// the conversion's name.
func diffConversions(current, desired []*Conversion) []Change {
	find := func(cs []*Conversion, name string) *Conversion {
		for _, c := range cs {
			if c.Name == name {
				return c
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropConversion, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddConversion, Table: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, Change{Kind: ChangeConversion, Table: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffTextSearch lists the changes between the text search dictionaries and configurations of
// the schemas. A change's Table is the dictionary's or configuration's name.
func diffTextSearch(current, desired *Schema) []Change {
	type named struct{ name, def string }
	diff := func(kinds [3]ChangeKind, current, desired []named) []Change {
		var out []Change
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
				out = append(out, Change{Kind: kinds[1], Table: c.name, From: c.def})
			}
		}
		for _, d := range desired {
			switch c := find(current, d.name); {
			case c == nil:
				out = append(out, Change{Kind: kinds[0], Table: d.name, To: d.def})
			case c.def != d.def:
				out = append(out, Change{Kind: kinds[2], Table: d.name, From: c.def, To: d.def})
			}
		}
		return out
	}
	dictionaries := func(s *Schema) []named {
		var out []named
		for _, d := range s.TextSearchDictionaries {
			out = append(out, named{d.Name, d.Def})
		}
		return out
	}
	configurations := func(s *Schema) []named {
		var out []named
		for _, c := range s.TextSearchConfigurations {
			out = append(out, named{c.Name, strings.Join(append([]string{c.Def}, c.Mappings...), ";\n")})
		}
		return out
	}
	out := diff([3]ChangeKind{AddTextSearchDictionary, DropTextSearchDictionary, ChangeTextSearchDictionary},
		dictionaries(current), dictionaries(desired))
	return append(out, diff([3]ChangeKind{AddTextSearchConfiguration, DropTextSearchConfiguration, ChangeTextSearchConfiguration},
		configurations(current), configurations(desired))...)
}

// diffSequences lists the changes between the sequences of the schemas. A change's Table is the
// sequence's name.
func diffSequences(current, desired []*Sequence) []Change {
	find := func(ss []*Sequence, name string) *Sequence {
		for _, s := range ss {
			if s.Name == name {
				return s
			}
		}
		return nil
	}
	def := func(s *Sequence) string {
		if s.OwnedBy.Relation == "" {
			return s.Def
		}
		return s.Def + " OWNED BY " + s.OwnedBy.Relation + "." + s.OwnedBy.Column
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropSequence, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddSequence, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, Change{Kind: ChangeSequence, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffRanges lists the changes between the range types of the schemas. A change's Table is the
// range type's name. A range type changes when its definition or that of its canonical function
// does.
func diffRanges(current, desired []*RangeType) []Change {
	def := func(r *RangeType) string {
		if r.Canonical == nil {
			return r.Def
		}
		return r.Canonical.Def + ";\n" + r.Def
	}
	find := func(rs []*RangeType, name string) *RangeType {
		for _, r := range rs {
			if r.Name == name {
				return r
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropRange, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddRange, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, Change{Kind: ChangeRange, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffEnums lists the changes between the enum types of the schemas. A change's Table is the
// enum type's name. When the labels of the current type are all kept, in their order, each label
// that comes is one AddEnumValue whose Object is the label; otherwise the type changes as a whole.
func diffEnums(current, desired []*EnumType) []Change {
	find := func(es []*EnumType, name string) *EnumType {
		for _, e := range es {
			if e.Name == name {
				return e
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropEnum, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		switch {
		case c == nil:
			out = append(out, Change{Kind: AddEnum, Table: d.Name, To: d.Def})
		case slices.Equal(keptLabels(c.Labels, d.Labels), c.Labels):
			for _, l := range d.Labels {
				if !slices.Contains(c.Labels, l) {
					out = append(out, Change{Kind: AddEnumValue, Table: d.Name, Object: l, To: l})
				}
			}
		default:
			out = append(out, Change{Kind: ChangeEnum, Table: d.Name, From: c.Def, To: d.Def})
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
func diffBaseTypes(current, desired []*BaseType) []Change {
	find := func(bs []*BaseType, name string) *BaseType {
		for _, b := range bs {
			if b.Name == name {
				return b
			}
		}
		return nil
	}
	def := func(b *BaseType) string {
		var defs []string
		for _, f := range b.Support {
			defs = append(defs, f.Def)
		}
		return strings.Join(append(defs, b.Def), ";\n")
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropBaseType, Table: c.Name, From: def(c)})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddBaseType, Table: d.Name, To: def(d)})
		case def(c) != def(d):
			out = append(out, Change{Kind: ChangeBaseType, Table: d.Name, From: def(c), To: def(d)})
		}
	}
	return out
}

// diffTypes lists the changes between the composite types of the schemas. A change's Table is the
// type's name, and Object the attribute's. The order of the attributes is not compared.
func diffTypes(current, desired []*CompositeType) []Change {
	find := func(ts []*CompositeType, name string) *CompositeType {
		for _, t := range ts {
			if t.Name == name {
				return t
			}
		}
		return nil
	}
	attribute := func(a *Column) string {
		if a.Collation == "" {
			return a.Type
		}
		return a.Type + " collate " + a.Collation
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropType, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		if c == nil {
			out = append(out, Change{Kind: AddType, Table: d.Name, To: d.Def})
			continue
		}
		cur := &Table{Columns: c.Attributes}
		des := &Table{Columns: d.Attributes}
		for _, a := range c.Attributes {
			if des.Column(a.Name) == nil {
				out = append(out, Change{Kind: DropTypeAttribute, Table: d.Name, Object: a.Name, From: attribute(a)})
			}
		}
		for _, a := range d.Attributes {
			switch ca := cur.Column(a.Name); {
			case ca == nil:
				out = append(out, Change{Kind: AddTypeAttribute, Table: d.Name, Object: a.Name, To: attribute(a)})
			case attribute(ca) != attribute(a):
				out = append(out, Change{Kind: ChangeTypeAttribute, Table: d.Name, Object: a.Name, From: attribute(ca), To: attribute(a)})
			}
		}
	}
	return out
}

// diffDomains lists the changes between the domains of the schemas. A change's Table is the
// domain's name, and Object the name of its check.
func diffDomains(current, desired []*Domain) []Change {
	find := func(ds []*Domain, name string) *Domain {
		for _, d := range ds {
			if d.Name == name {
				return d
			}
		}
		return nil
	}
	check := func(ks []*Constraint, name string) *Constraint {
		for _, k := range ks {
			if k.Name == name {
				return k
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropDomain, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		c := find(current, d.Name)
		if c == nil {
			out = append(out, Change{Kind: AddDomain, Table: d.Name, To: d.Def})
			continue
		}
		add := func(kind ChangeKind, object, from, to string) {
			if from != to {
				out = append(out, Change{Kind: kind, Table: d.Name, Object: object, From: from, To: to})
			}
		}
		add(ChangeDomainType, "", c.Type, d.Type)
		add(ChangeDomainCollation, "", c.Collation, d.Collation)
		add(ChangeDomainDefault, "", c.Default, d.Default)
		switch {
		case d.NotNull && !c.NotNull:
			out = append(out, Change{Kind: SetDomainNotNull, Table: d.Name})
		case c.NotNull && !d.NotNull:
			out = append(out, Change{Kind: DropDomainNotNull, Table: d.Name})
		}
		for _, k := range c.Checks {
			if check(d.Checks, k.Name) == nil {
				out = append(out, Change{Kind: DropDomainCheck, Table: d.Name, Object: k.Name, From: k.Def})
			}
		}
		for _, k := range d.Checks {
			switch ck := check(c.Checks, k.Name); {
			case ck == nil:
				out = append(out, Change{Kind: AddDomainCheck, Table: d.Name, Object: k.Name, To: k.Def})
			case ck.Def != k.Def:
				out = append(out, Change{Kind: ChangeDomainCheck, Table: d.Name, Object: k.Name, From: ck.Def, To: k.Def})
			}
		}
	}
	return out
}

// diffCollations lists the changes between the collations of the schema.
func diffCollations(current, desired []*Collation) []Change {
	find := func(cs []*Collation, name string) *Collation {
		for _, c := range cs {
			if c.Name == name {
				return c
			}
		}
		return nil
	}
	var out []Change
	for _, c := range current {
		if find(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropCollation, Table: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := find(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddCollation, Table: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, Change{Kind: ChangeCollation, Table: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

// diffRules lists the changes between the rules of the table or view named on.
func diffRules(on string, current, desired []*Rule) []Change {
	var out []Change
	for _, c := range current {
		if findRule(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropRule, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := findRule(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddRule, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, Change{Kind: ChangeRule, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		}
	}
	return out
}

func diffTriggers(on string, current, desired []*Trigger) []Change {
	var out []Change
	for _, c := range current {
		if trigger(desired, c.Name) == nil {
			out = append(out, Change{Kind: DropTrigger, Table: on, Object: c.Name, From: c.Def})
		}
	}
	for _, d := range desired {
		switch c := trigger(current, d.Name); {
		case c == nil:
			out = append(out, Change{Kind: AddTrigger, Table: on, Object: d.Name, To: d.Def})
		case c.Def != d.Def:
			out = append(out, Change{Kind: ChangeTrigger, Table: on, Object: d.Name, From: c.Def, To: d.Def})
		case c.Enabled != d.Enabled:
			out = append(out, Change{Kind: ChangeTriggerEnabled, Table: on, Object: d.Name, From: c.Enabled, To: d.Enabled})
		}
	}
	return out
}

func constraintObject(c *Constraint) string {
	if c.Name != "" {
		return c.Name
	}
	return c.Column
}

// identity describes the identity of a column with the options of its sequence, or is empty.
func identity(c *Column) string {
	if c.Identity == "" {
		return ""
	}
	return "generated " + strings.ToLower(c.Identity) + " as identity (" + c.IdentityOptions + ")"
}

// columnOptions describes a column's storage, compression, statistics target and options.
func columnOptions(c *Column) string {
	var out []string
	for _, o := range [][2]string{{"storage", c.Storage}, {"compression", c.Compression}, {"statistics", c.Statistics}} {
		if o[1] != "" {
			out = append(out, o[0]+" "+o[1])
		}
	}
	return strings.Join(append(out, c.Parameters...), ", ")
}

func generated(c *Column) string {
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
func viewDef(v *View) string {
	if v.Options == "" {
		return v.Def
	}
	return v.Def + " with (" + v.Options + ")"
}

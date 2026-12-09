// SPDX-License-Identifier: MIT

package schemycro

import "fmt"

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

// Change is one difference between the current and the desired schema.
type Change struct {
	Kind ChangeKind
	// Table is the table, the view or the materialized view the change is about, the
	// signature of the function (see Function.Signature), the name of the collation, of the
	// domain, of the composite type, of the range type, of the enum type, of the base type, of
	// the conversion, of the sequence, of the text search dictionary or configuration; for an
	// operator, its name and operand types, such as "===(integer, integer)"; for an operator
	// class or family, its name and method, such as "abs_ops USING btree".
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

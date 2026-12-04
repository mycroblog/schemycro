// SPDX-License-Identifier: MIT

package schemycro

// Schema is the inspected state of the tables, views and functions of one PostgreSQL schema or
// one SQLite database, in the canonical form its dialect reads from the catalog. The text of its
// definitions (each Def) is the database's own, which may change with its version or the
// library's; it is for comparing and showing, not for parsing. Every other exported field of the
// model is part of what a version promises: names, signatures (see Function.Signature), and
// the dependencies the database records, which Uses and DependsOn hold.
type Schema struct {
	// Name is the PostgreSQL schema the objects belong to. It is empty on SQLite.
	Name   string
	Tables []*Table
	Views  []*View
	// VirtualTables are SQLite's virtual tables, of the FTS5 module. They are empty on
	// PostgreSQL. The tables their module creates to hold their rows (shadow tables) are not
	// among Tables.
	VirtualTables []*VirtualTable
	// MaterializedViews are PostgreSQL's materialized views. They are empty on SQLite.
	MaterializedViews []*MaterializedView
	// Functions are PostgreSQL's functions and procedures. They are empty on SQLite.
	Functions []*Function
	// Collations are the collations PostgreSQL's schema creates. They are empty on SQLite.
	Collations []*Collation
	// Operators, OperatorClasses and OperatorFamilies are those PostgreSQL's schema creates. They
	// are empty on SQLite. The DependsOn lists of what uses one hold its Signature.
	Operators        []*Operator
	OperatorClasses  []*OperatorClass
	OperatorFamilies []*OperatorFamily
	// TextSearchDictionaries and TextSearchConfigurations are those PostgreSQL's schema
	// creates. They are empty on SQLite. The DependsOn lists of what uses one hold its
	// Signature.
	TextSearchDictionaries   []*TextSearchDictionary
	TextSearchConfigurations []*TextSearchConfiguration
	// Domains are the domains PostgreSQL's schema creates. They are empty on SQLite. The
	// DependsOn lists of what uses one, columns of the domain included, hold its Signature.
	Domains []*Domain
	// Types are the composite types PostgreSQL's schema creates. They are empty on SQLite. The
	// DependsOn lists of what uses one, columns of the type included, hold its Signature.
	Types []*CompositeType
	// Ranges are the range types PostgreSQL's schema creates. They are empty on SQLite. The
	// DependsOn lists of what uses one, columns of the range type or of its multirange type
	// included, hold its Signature.
	Ranges []*RangeType
	// Enums are the enum types PostgreSQL's schema creates. They are empty on SQLite. The
	// DependsOn lists of what uses one, columns of the type or of an array of it included, hold
	// its Signature.
	Enums []*EnumType
	// BaseTypes are the base types and shell types PostgreSQL's schema creates. They are empty
	// on SQLite. The DependsOn lists of what uses one, columns of the type or of an array of it
	// included, hold its Signature.
	BaseTypes []*BaseType
	// Conversions are the encoding conversions PostgreSQL's schema creates. They are empty on
	// SQLite.
	Conversions []*Conversion
	// Sequences are the sequences PostgreSQL's schema creates, those of serial columns included.
	// They are empty on SQLite. The DependsOn lists of
	// what uses one, defaults that call nextval on it included, hold its Signature.
	Sequences []*Sequence
}

// Sequence is a PostgreSQL sequence. Its current value is state, not schema: it is neither read
// nor compared.
type Sequence struct {
	Name string
	// Type, Start, Increment, Min, Max, Cache and Cycle are its options.
	Type                       string
	Start, Increment, Min, Max int64
	Cache                      int64
	Cycle                      bool
	// OwnedBy is the column that owns it, which drops it when it is dropped, or the zero Use.
	OwnedBy Use
	// Def is the CREATE SEQUENCE statement that creates it, without its owner.
	Def string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the sequence, such as "sequence orders_id_seq()".
func (s *Sequence) Signature() string { return "sequence " + s.Name + "()" }

// EnumType is a PostgreSQL enum type (CREATE TYPE ... AS ENUM).
type EnumType struct {
	Name string
	// Labels are its labels, in their sort order.
	Labels []string
	// Def is the CREATE TYPE statement that creates it.
	Def string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the enum type, such as "enum mood()".
func (e *EnumType) Signature() string { return "enum " + e.Name + "()" }

// BaseType is a PostgreSQL base type (CREATE TYPE name (INPUT = ..., OUTPUT = ...)), or a shell
// type (CREATE TYPE name) that nothing completes.
type BaseType struct {
	Name string
	// Properties are the options of CREATE TYPE, in canonical form and order, such as
	// "INPUT = t_in" or "PASSEDBYVALUE". A shell type has none.
	Properties []string
	// Support are its support functions that take or return it: its input and output
	// functions, and its receive and send functions. The plan creates them between the shell
	// type and the type, and drops them with the type; the schema's Functions leave them out.
	Support []*Function
	// Def is the CREATE TYPE statement that creates it.
	Def string
	// DependsOn lists the signatures of the schema's functions and types it uses, such as its
	// typmod functions or its element type. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the base type, such as "base type point2()".
func (b *BaseType) Signature() string { return "base type " + b.Name + "()" }

// RangeType is a PostgreSQL range type (CREATE TYPE ... AS RANGE).
type RangeType struct {
	Name string
	// Subtype is the type of its bounds.
	Subtype string
	// OperatorClass is the operator class of the subtype it orders by, or "" for the subtype's
	// default.
	OperatorClass string
	// Collation is the collation it orders by, or "" for the subtype's default.
	Collation string
	// SubtypeDiff is its difference function, or "".
	SubtypeDiff string
	// Multirange is the name of its multirange type.
	Multirange string
	// Canonical is its canonical function, which takes and returns it, or nil. The plan creates
	// and drops it with the range type, and the schema's Functions leave it out.
	Canonical *Function
	// Def is the CREATE TYPE statement that creates it.
	Def string
	// DependsOn lists the signatures of the schema's functions, operator classes, types and
	// domains it uses. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the range type, such as "range floatrange()".
func (r *RangeType) Signature() string { return "range " + r.Name + "()" }

// CompositeType is a PostgreSQL composite type (CREATE TYPE ... AS (...)).
type CompositeType struct {
	Name string
	// Attributes are its attributes in order, with their names, types and collations.
	Attributes []*Column
	// Def is the CREATE TYPE statement that creates it.
	Def string
	// DependsOn lists the signatures of the schema's types and domains its attributes are of.
	// Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the type, such as "type point3()".
func (t *CompositeType) Signature() string { return "type " + t.Name + "()" }

// Domain is a PostgreSQL domain.
type Domain struct {
	Name string
	// Type is its base type, and Collation its collation when it is not that of its base type.
	Type, Collation string
	NotNull         bool
	// Default is its default expression, or empty for none.
	Default string
	// Checks are its CHECK constraints, of kind Check.
	Checks []*Constraint
	// Def is the CREATE DOMAIN statement that creates it, with its default, NOT NULL and checks.
	Def string
	// DependsOn lists the signatures of the schema's functions its default and checks call, and
	// of the domain it is based on. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature identifies the domain, such as "domain email()".
func (d *Domain) Signature() string { return "domain " + d.Name + "()" }

// TextSearchDictionary is a PostgreSQL text search dictionary.
type TextSearchDictionary struct {
	Name string
	// Template is its template, and Options its options as PostgreSQL stores them ("name =
	// 'value'", joined by ", "), empty for none.
	Template, Options string
	// Def is the CREATE TEXT SEARCH DICTIONARY statement that creates it.
	Def string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the dictionary, such as "text search dictionary english_stem()".
func (d *TextSearchDictionary) Signature() string { return "text search dictionary " + d.Name + "()" }

// Conversion is a PostgreSQL encoding conversion (CREATE CONVERSION).
type Conversion struct {
	Name string
	// Def is the CREATE CONVERSION statement that creates it.
	Def string
	// DependsOn lists the signature of its function when the schema has it. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the conversion, such as "conversion utf8_to_latin1()".
func (c *Conversion) Signature() string { return "conversion " + c.Name + "()" }

// TextSearchConfiguration is a PostgreSQL text search configuration.
type TextSearchConfiguration struct {
	Name string
	// Parser is its parser.
	Parser string
	// Def is the CREATE TEXT SEARCH CONFIGURATION statement that creates it, and Mappings the
	// ALTER TEXT SEARCH CONFIGURATION ... ADD MAPPING statements that give it its mappings, one
	// per token type in the parser's order.
	Def      string
	Mappings []string
	// DependsOn lists the signatures of the schema's dictionaries it maps to. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the configuration, such as "text search configuration english()".
func (c *TextSearchConfiguration) Signature() string {
	return "text search configuration " + c.Name + "()"
}

// Operator is a PostgreSQL operator. Its name and the types of its operands identify it.
type Operator struct {
	Name string
	// Left and Right are the types of its operands, as PostgreSQL writes them; Left is "NONE"
	// for a prefix operator.
	Left, Right string
	// Def is the CREATE OPERATOR statement that creates it, written from the catalog.
	Def string
	// DependsOn lists the signatures of the schema's functions it calls. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the operator, such as "operator ===(integer, integer)".
func (o *Operator) Signature() string {
	return "operator " + o.Name + "(" + o.Left + ", " + o.Right + ")"
}

// OperatorClass is a PostgreSQL operator class. Its name and its index method identify it.
type OperatorClass struct {
	Name, Method string
	// Def is the CREATE OPERATOR CLASS statement that creates it, with its family and its
	// operators and support functions, written from the catalog.
	Def string
	// DependsOn lists the signatures of the schema's operator family, operators and functions
	// it uses. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the operator class, such as "operator class abs_ops USING btree()".
func (c *OperatorClass) Signature() string {
	return "operator class " + c.Name + " USING " + c.Method + "()"
}

// OperatorFamily is a PostgreSQL operator family. Its name and its index method identify it.
type OperatorFamily struct {
	Name, Method string
	// Def is the CREATE OPERATOR FAMILY statement that creates it.
	Def string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Signature identifies the operator family, such as "operator family abs_ops USING btree()".
func (f *OperatorFamily) Signature() string {
	return "operator family " + f.Name + " USING " + f.Method + "()"
}

// Collation is a PostgreSQL collation created in the schema.
type Collation struct {
	Name string
	// Def is the CREATE COLLATION statement that creates it, written from the catalog: its
	// provider, locale, rules and whether it is deterministic.
	Def string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Table returns the table named name, or nil.
func (s *Schema) Table(name string) *Table {
	for _, t := range s.Tables {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// View returns the view named name, or nil.
func (s *Schema) View(name string) *View {
	for _, v := range s.Views {
		if v.Name == name {
			return v
		}
	}
	return nil
}

// VirtualTable returns the virtual table named name, or nil.
func (s *Schema) VirtualTable(name string) *VirtualTable {
	for _, v := range s.VirtualTables {
		if v.Name == name {
			return v
		}
	}
	return nil
}

// MaterializedView returns the materialized view named name, or nil.
func (s *Schema) MaterializedView(name string) *MaterializedView {
	for _, m := range s.MaterializedViews {
		if m.Name == name {
			return m
		}
	}
	return nil
}

// Function returns the function or procedure whose signature (see Function.Signature) is
// signature, or nil.
func (s *Schema) Function(signature string) *Function {
	for _, f := range s.Functions {
		if f.Signature() == signature {
			return f
		}
	}
	return nil
}

// Table is a table with its columns, its constraints, the indexes that back no constraint, and
// its triggers.
type Table struct {
	Name        string
	Columns     []*Column
	Constraints []*Constraint
	Indexes     []*Index
	Triggers    []*Trigger
	// Statistics are the table's extended statistics objects, on PostgreSQL.
	Statistics []*Statistics
	// Policies are the table's row-level security policies, on PostgreSQL.
	Policies []*Policy
	// Rules are the table's rules, on PostgreSQL.
	Rules []*Rule
	// RowSecurity and ForceRowSecurity report, on PostgreSQL, whether row-level security is
	// enabled on the table, and whether it applies to the table's owner too.
	RowSecurity, ForceRowSecurity bool
	// Options are the table's options joined by ", ": on SQLite, "strict" and "without rowid",
	// lower case and sorted; on PostgreSQL, "unlogged", Parameters, and "replica identity" with
	// ReplicaIdentity. Diff compares them.
	Options string
	// Unlogged reports, on PostgreSQL, whether the table is unlogged.
	Unlogged bool
	// Parameters are, on PostgreSQL, the table's storage parameters as name=value, those of its
	// TOAST table prefixed with "toast.", sorted.
	Parameters []string
	// PartitionBy is, on PostgreSQL, the partition key of a partitioned table as
	// pg_get_partkeydef writes it, such as "RANGE (created_at)"; empty for a table that is not
	// partitioned.
	PartitionBy string
	// PartitionOf is, on PostgreSQL, the partitioned table a partition belongs to, and
	// PartitionBound its bound as pg_get_expr writes it, such as "FOR VALUES FROM (0) TO (10)" or
	// "DEFAULT"; both are empty for a table that is not a partition. A partition's columns are its
	// partitioned table's.
	PartitionOf, PartitionBound string
	// ReplicaIdentity is, on PostgreSQL, the table's replica identity when it is not the default:
	// "full", "nothing", or "index" and the name of the index. It is empty for the default.
	ReplicaIdentity string
	// SQL is SQLite's CREATE TABLE statement as stored in sqlite_schema. It is empty on
	// PostgreSQL.
	SQL string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Column returns the column named name, or nil.
func (t *Table) Column(name string) *Column {
	for _, c := range t.Columns {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Constraint returns the constraint whose key (see Constraint.Key) is key, or nil.
func (t *Table) Constraint(key string) *Constraint {
	for _, c := range t.Constraints {
		if c.Key() == key {
			return c
		}
	}
	return nil
}

// Index returns the index named name, or nil.
func (t *Table) Index(name string) *Index { return index(t.Indexes, name) }

func index(indexes []*Index, name string) *Index {
	for _, i := range indexes {
		if i.Name == name {
			return i
		}
	}
	return nil
}

// Column is a column of a table.
type Column struct {
	Name string
	// Type is the column's type: format_type on PostgreSQL, the normalized declared type on
	// SQLite.
	Type    string
	NotNull bool
	// Default is the default expression, or empty for none.
	Default string
	// Collation is the column's collation when it is not the default of its type, or empty.
	Collation string
	// Generated is the expression of a generated column, or empty for an ordinary column.
	Generated string
	// GeneratedStored reports whether a generated column is stored rather than virtual.
	GeneratedStored bool
	// Identity is, on PostgreSQL, "ALWAYS" or "BY DEFAULT" for an identity column, or empty.
	Identity string
	// IdentityOptions are the options of an identity column's sequence other than its type,
	// such as "INCREMENT BY 1 MINVALUE 1 MAXVALUE 2147483647 START WITH 1 CACHE 1 NO CYCLE".
	// Its current value is state, not schema: it is neither read nor compared.
	IdentityOptions string
	// Uses lists, on PostgreSQL, the columns of the table that the expression of a generated
	// column reads, from pg_depend. PostgreSQL refuses to change their type while the generated
	// column exists. Diff ignores it, as the expression determines it.
	Uses []string
	// DependsOn lists, on PostgreSQL, the signatures (see Function.Signature) of the schema's
	// functions that the column's default or generation expression calls. Diff ignores it.
	DependsOn []string
	// Storage, Compression and Statistics are, on PostgreSQL, the column's storage ("plain",
	// "external", "extended", "main"), compression method and statistics target when they are
	// not the default, and Parameters its options (SET (...)) as name=value, sorted.
	Storage, Compression, Statistics string
	Parameters                       []string
	// Def holds, on SQLite, the normalized clauses of the column definition that the other
	// fields and the column's constraints do not represent, such as a conflict clause. It is
	// empty on PostgreSQL.
	Def string
	// SQL is, on SQLite, the column definition as written, name included, used to add the
	// column. It is empty on PostgreSQL.
	SQL string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges the owner of its table or view grants on the
	// column, sorted, written as on the table (see Table.Privileges). A column has none by
	// default.
	Privileges []string
}

// ConstraintKind is the kind of a table constraint.
type ConstraintKind string

// The kinds of constraint. A NOT NULL constraint is a property of its column (Column.NotNull).
const (
	PrimaryKey ConstraintKind = "primary key"
	Unique     ConstraintKind = "unique"
	Check      ConstraintKind = "check"
	ForeignKey ConstraintKind = "foreign key"
	// Exclusion is a PostgreSQL exclusion constraint.
	Exclusion ConstraintKind = "exclusion"
)

// Constraint is a primary key, unique, check, foreign-key, or exclusion constraint.
type Constraint struct {
	// Name is the constraint's name. On SQLite it is empty unless the definition names it.
	Name string
	Kind ConstraintKind
	// Column is the column a SQLite column constraint is written on. It is empty for a table
	// constraint, and always on PostgreSQL.
	Column string
	// Def is the definition: pg_get_constraintdef on PostgreSQL, the normalized text of the
	// clause on SQLite.
	Def string
	// References is the table a foreign key references, or empty.
	References string
	// Inherited reports, on PostgreSQL, that a partition has the constraint from its partitioned
	// table, which creates it: Diff ignores it while the table stays a partition.
	Inherited bool
	// Index is, on PostgreSQL, the CREATE INDEX statement of the index a primary key or a unique
	// constraint uses, written as Index.Def; empty for other constraints. Diff ignores it, as
	// Def determines it.
	Index string
	// DependsOn lists, on PostgreSQL, the signatures of the schema's functions that a check
	// calls. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Key identifies the constraint within its table: its name, or, for an unnamed SQLite
// constraint, its kind, column, and definition.
func (c *Constraint) Key() string {
	if c.Name != "" {
		return "name " + c.Name
	}
	return string(c.Kind) + " " + c.Column + " " + c.Def
}

// Index is an index that backs no constraint.
type Index struct {
	Name   string
	Unique bool
	// Def is the canonical CREATE INDEX statement: pg_get_indexdef with the schema
	// qualification removed on PostgreSQL, the normalized stored statement on SQLite.
	Def string
	// Inherited reports, on PostgreSQL, that a partition has the index from its partitioned
	// table, which creates it: Diff ignores it while the table stays a partition.
	Inherited bool
	// Invalid reports, on PostgreSQL, that the index is not valid (indisvalid), as a failed
	// CREATE INDEX CONCURRENTLY leaves it: Diff reports a change, so that the plan builds it
	// again.
	Invalid bool
	// SQL is SQLite's CREATE INDEX statement as stored in sqlite_schema, used to create the
	// index. It is empty on PostgreSQL.
	SQL string
	// DependsOn lists, on PostgreSQL, the signatures of the schema's functions that the index
	// calls. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// VirtualTable is a SQLite virtual table: CREATE VIRTUAL TABLE name USING module(arguments).
type VirtualTable struct {
	Name string
	// Module is the module that implements the table, such as "fts5".
	Module string
	// Arguments are the module's arguments, normalized, such as "title" or
	// "content='doc'".
	Arguments []string
	// Def is the normalized statement, which Diff compares.
	Def string
	// SQL is the CREATE VIRTUAL TABLE statement as stored in sqlite_schema, used to create the
	// table.
	SQL string
}

// View is a view, with its triggers.
type View struct {
	Name     string
	Triggers []*Trigger
	// Rules are, on PostgreSQL, the view's rules other than the one that defines its query.
	Rules []*Rule
	// Def is the view's query as the dialect reads it back: pg_get_viewdef on PostgreSQL, the
	// normalized stored statement on SQLite.
	Def string
	// Options are PostgreSQL's view options (such as "check_option=local" or
	// "security_barrier=true"), sorted and joined by ", ". They are empty on SQLite.
	Options string
	// Columns are, on PostgreSQL, the view's columns with their names, types and collations,
	// which tell whether CREATE OR REPLACE VIEW can change it. Diff ignores them, as the query
	// determines them.
	Columns []*Column
	// Uses lists what the view reads: tables and views, and on PostgreSQL their columns. The
	// planners order the plan by it. Diff ignores it, as the query determines it.
	Uses []Use
	// DependsOn lists, on PostgreSQL, the signatures of the schema's functions that the view
	// calls. Diff ignores it.
	DependsOn []string
	// SQL is SQLite's CREATE VIEW statement as stored in sqlite_schema, used to create the view.
	// It is empty on PostgreSQL.
	SQL string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Statistics is a PostgreSQL extended statistics object (CREATE STATISTICS) on a table.
type Statistics struct {
	Name string
	// Def is pg_get_statisticsobjdef with the schema qualification removed.
	Def string
	// Target is the statistics target when it is not the default, or empty.
	Target string
	// Uses lists the columns of its table it uses, and DependsOn the signatures of the schema's
	// functions its expressions call. Diff ignores them, as Def determines them.
	Uses      []string
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Rule is a PostgreSQL rule (CREATE RULE) on a table or a view.
type Rule struct {
	Name string
	// Def is pg_get_ruledef with the schema qualification of its table or view removed.
	Def string
	// Uses lists the tables and views of the schema, and their columns, that the rule reads,
	// its own table or view included, and DependsOn the signatures of the schema's functions it
	// calls. Diff ignores them, as Def determines them.
	Uses      []Use
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// findRule returns the rule of rules named name, or nil.
func findRule(rules []*Rule, name string) *Rule {
	for _, r := range rules {
		if r.Name == name {
			return r
		}
	}
	return nil
}

// Policy is a PostgreSQL row-level security policy of a table.
type Policy struct {
	Name string
	// Def is the CREATE POLICY statement that creates the policy, written from the catalog.
	Def string
	// Command is the command it applies to (ALL, SELECT, INSERT, UPDATE or DELETE), Permissive
	// whether it is permissive rather than restrictive, Roles the roles it applies to, sorted
	// and joined by ", ", and Using and Check its USING and WITH CHECK expressions, empty for
	// none. Diff ignores them, as Def holds them.
	Command    string
	Permissive bool
	Roles      string
	Using      string
	Check      string
	// Uses lists the tables and views of the schema, and their columns, that its expressions
	// read, and DependsOn the signatures of the schema's functions they call. Diff ignores
	// them, as Def determines them.
	Uses      []Use
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// Trigger returns the trigger of the table named name, or nil.
func (t *Table) Trigger(name string) *Trigger { return trigger(t.Triggers, name) }

// Trigger returns the trigger of the view named name, or nil.
func (v *View) Trigger(name string) *Trigger { return trigger(v.Triggers, name) }

func trigger(triggers []*Trigger, name string) *Trigger {
	for _, tg := range triggers {
		if tg.Name == name {
			return tg
		}
	}
	return nil
}

// Trigger is a trigger on a table or a view.
type Trigger struct {
	Name string
	// Def is the trigger's definition as the dialect reads it back: pg_get_triggerdef with the
	// schema qualification removed on PostgreSQL, the normalized stored statement on SQLite.
	Def string
	// SQL is SQLite's CREATE TRIGGER statement as stored in sqlite_schema, used to create the
	// trigger. It is empty on PostgreSQL.
	SQL string
	// Enabled is, on PostgreSQL, when the trigger fires if not as by default: "disabled",
	// "replica" or "always". It is empty for the default.
	Enabled string
	// Uses lists what the trigger uses: on SQLite, the tables and views its text names, its own
	// included; on PostgreSQL, the columns of its table that its UPDATE OF and WHEN clauses
	// name. The planners order the plan by it. Diff ignores it, as the definition determines it.
	Uses []Use
	// DependsOn lists, on PostgreSQL, the signature of the schema's function the trigger
	// executes, if it is one of the schema's. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
}

// MaterializedView is a PostgreSQL materialized view: a view whose rows are stored, with the
// indexes on them. Its View holds its query, options, columns, what it uses and its owner; it has
// no triggers.
type MaterializedView struct {
	View
	Indexes []*Index
}

// Index returns the index of the materialized view named name, or nil.
func (m *MaterializedView) Index(name string) *Index { return index(m.Indexes, name) }

// Use is a table or view that a view reads, or one of its columns.
type Use struct {
	// Relation is the name of the table or view.
	Relation string
	// Column is the column of Relation that is read, or empty for the relation itself.
	Column string
}

// Function is a PostgreSQL function or procedure. Its name and the types of its arguments
// identify it: an overload is another function.
type Function struct {
	Name string
	// Args are the types of the arguments that identify the function, as PostgreSQL writes them,
	// joined by ", ".
	Args string
	// Kind is what it is: "function", "procedure", "window" (a window function), "aggregate",
	// "ordered-set aggregate" or "hypothetical-set aggregate". CREATE OR REPLACE cannot change
	// it.
	Kind string
	// Def is the statement that creates the function, as PostgreSQL reads it back; for an
	// aggregate, the CREATE OR REPLACE AGGREGATE statement built from its definition.
	Def string
	// Returns is the function's result type, and Params its parameters with their names, modes
	// and defaults, as PostgreSQL writes them. CREATE OR REPLACE cannot change them. Diff ignores
	// them, as Def holds them.
	Returns string
	Params  string
	// Uses lists the tables and views of the schema the function depends on, and their columns,
	// such as those a body in standard SQL reads. The planner orders the plan by it. Diff ignores
	// it, as the definition determines it.
	Uses []Use
	// DependsOn lists the signatures of the schema's other functions that a body in standard SQL
	// calls. Diff ignores it.
	DependsOn []string
	// Comment is, on PostgreSQL, its comment (COMMENT ON), or empty.
	Comment string
	// Privileges are, on PostgreSQL, the privileges its owner grants on it, sorted, such as
	// "PUBLIC SELECT" or "reader INSERT WITH GRANT OPTION", with grantees quoted where they need
	// it and OWNER standing for its owner: its defaults when nothing grants or revokes any.
	Privileges []string
	// DefaultPrivileges are, on PostgreSQL, its privileges when nothing grants or revokes any,
	// written the same way. Diff ignores it.
	DefaultPrivileges []string
	// Owner is, on PostgreSQL, the role that owns it, quoted where it needs it. Diff ignores it:
	// owners are not compared.
	Owner string
}

// Signature is the name and the argument types of the function, such as "f(integer, text)".
func (f *Function) Signature() string { return f.Name + "(" + f.Args + ")" }

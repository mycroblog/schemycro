# schemycro

[![CI](https://github.com/mycroblog/schemycro/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/mycroblog/schemycro/actions/workflows/ci.yml?query=branch%3Amain)
[![Go Reference](https://pkg.go.dev/badge/github.com/mycroblog/schemycro.svg)](https://pkg.go.dev/github.com/mycroblog/schemycro)
[![Version](https://img.shields.io/github/v/tag/mycroblog/schemycro?sort=semver&label=version)](https://github.com/mycroblog/schemycro/tags)

Declarative schema management for SQLite and PostgreSQL in Go. You declare the schema you want as SQL.
schemycro brings a database to it without migration files: it inspects, diffs, plans and applies the changes.

- The desired schema is run on a scratch database, so the database parses and validates the SQL. schemycro then reads both
  databases back: PostgreSQL's catalog in canonical form, and SQLite's stored `CREATE` statements, normalized and
  cross-checked with its pragmas.
- It handles tables, columns, indexes (partial and expression ones included), primary keys, unique constraints, `CHECK`s,
  foreign keys, defaults, collations, generated columns, views, triggers, SQLite's `STRICT` and `WITHOUT ROWID`, and
  PostgreSQL's sequences (`serial` included), identity columns, domains, composite and range types, collations,
  operators, operator classes and families, text search dictionaries and configurations, exclusion constraints, extended
  statistics, row-level security and policies, rules, table and column options, materialized views, functions,
  aggregates and procedures, the comments on all of these, and the privileges on tables, columns, views, sequences,
  functions and types.
- Every change carries a kind and says whether it loses data, so that a caller can refuse destructive changes.
- It uses `database/sql` and leaves the choice of driver to the caller. It needs no cgo.

It is built for [`my`](https://github.com/mycroblog/my), the ActivityPub server of mycroblog
([ADR-0023](https://github.com/mycroblog/my/blob/main/docs/adr/0023-declarative-schema-management.md)), and it knows nothing about it.

```sh
go get github.com/mycroblog/schemycro@v0.1.0
```

## Use

Each dialect package (`sqlite`, `postgres`) implements `schemycro.Dialect`. Read the desired schema on a scratch
database, read the target, plan, check the changes, and apply:

```go
d := postgres.New("public") // or sqlite.New()

desired, err := d.Desired(ctx, dev, ddl) // dev: a scratch connection
if err != nil { ... }
current, err := d.Inspect(ctx, conn)
if err != nil { ... }
plan, err := d.Plan(current, desired)
if err != nil { ... }
for _, c := range plan.Changes {
	if c.Destructive() {
		return fmt.Errorf("refusing %s", c) // a dropped table or column
	}
}
err = d.Apply(ctx, conn, plan) // one transaction
```

`plan.Statements` is the SQL that `Apply` runs, for a dry run. A schema object the library does not handle makes
`Inspect` and `Desired` return a `*schemycro.UnsupportedError` that names it.

### The scratch database

- **PostgreSQL**: `dev` is any connection to a database where the caller may create a schema, such as the target
  database itself. `Desired` creates a schema with a unique name, runs the DDL there with `search_path` set to it and
  `public` (for extensions), and inspects it, all in one transaction that it rolls back: nothing remains, whatever
  happens. Extensions the schema needs must exist beforehand (`CREATE EXTENSION` in `public`).
- **SQLite**: `dev` must be an empty database, such as a new in-memory one opened with a single connection. The tables
  stay in it. Functions the schema calls, in defaults too, must exist on `dev`: SQLite checks a default only when a row
  uses it, a view only when it is read, and a trigger only when it fires, so `Desired` compiles each view, each trigger
  and the defaults of each table, and refuses one that does not compile.

### Applying

- **PostgreSQL**: one transaction, with `search_path` set to the target schema. The plan merges the actions on a table
  into one `ALTER TABLE`, casts type changes with `USING`, and drops and re-adds the foreign keys around a change of the
  key they reference. A view changes with `CREATE OR REPLACE VIEW` when PostgreSQL allows it (its columns stay, and new
  ones go last). Otherwise it is dropped first and created last, as is every view that reads a view so dropped, a table
  that goes, or a column that goes or changes its type or collation; views are dropped and created in dependency
  order. A view created again gets back its owner, the privileges its owner granted, and its comment.
  A materialized view that changes is dropped and created `WITH DATA`, with its indexes, in the same order as views; so
  is one whose rows would be stale: one that calls a function whose body changes or reads a view whose query changes.
  It gets back its owner, privileges and comment too.
  A function or procedure changes with `CREATE OR REPLACE` when it keeps its kind, result type and parameters (names,
  modes and defaults). Otherwise it is dropped and created, as is every function that reads what goes or changes type
  as above, or calls a function so dropped; the defaults, generated columns, checks, indexes and views that call it are
  removed before and put back after. Functions and views are dropped, dependents first, and created in one dependency
  order, so that a function in standard SQL can read a view. When a body changes in place, the stored generated columns, the indexes and the
  checks that call the function are computed and checked again, as PostgreSQL does not. A function created again gets
  back its owner, the privileges its owner granted, and its comment. PostgreSQL checks a PL/pgSQL body only when it
  runs: a plan can create one that fails then. A trigger that changes is dropped and created; so is one whose view is
  dropped, that uses a column that goes or changes its type or collation, or whose `WHEN` clause calls a function so
  dropped. Triggers are dropped first and created last. A table's logging, storage parameters (its TOAST table's
  included) and replica identity, and its columns' storage, compression, statistics target and options, are set after
  the indexes; the replica identity again when the plan re-creates the index it uses, and a column's options again when
  the plan adds it again or changes its type. An extended statistics object that changes, or that uses a column the
  plan drops, adds again or retypes (which resets its statistics target), or a function it changes, is dropped first
  and created after the options, with its target. Row-level security is enabled, disabled, forced or not with the
  options. A policy is dropped first and created last when it goes, when `ALTER POLICY` cannot change it (its command
  or kind changes, or it loses a `USING` or `WITH CHECK`), or when it reads a table, view or column, or calls a
  function, that the plan drops or retypes; otherwise a changed policy is altered last. A rule is dropped first and
  created last when it goes, when its table or view goes or is created again, or when it reads what the plan drops or
  retypes, or calls a function the plan drops; otherwise a changed rule is replaced last (`CREATE OR REPLACE RULE`).
  The schema's collations are created first and dropped last. A changed collation is renamed and created again first;
  the columns that use it are changed to the new one, and the indexes, constraints, views and other objects that name
  it are built again, before the old one is dropped. If something still uses the old one, that drop fails and `Apply`
  rolls back. Operators, operator classes and families are planned like functions: each is created after the
  functions and operators it uses and before what uses it, and dropped in the reverse order; one that changes, or that
  uses a function the plan drops, is dropped and created again with what uses it. An index whose operator class uses
  a function whose body changes is built again. Text search dictionaries and configurations are planned the same way,
  but one that keeps its template or parser is changed in place (`ALTER TEXT SEARCH DICTIONARY`, `... CONFIGURATION
  ... DROP/ADD MAPPING`), and then the indexes and stored generated columns that use it are built and computed again.
  So are domains: a domain changes its default, `NOT NULL` and checks in place (`ALTER DOMAIN`), and one whose base
  type or collation changes is dropped and created again, with its columns cast to the old base type before and back
  after, and what uses it dropped and created again. Composite types are created before what uses them and dropped
  after; their attributes change in place (`ALTER TYPE ... DROP/ADD ATTRIBUTE`, `ALTER ATTRIBUTE ... TYPE`). PostgreSQL
  refuses to change the type of an attribute while a column holds the type, so the columns that hold it, themselves
  or through other types, are cast to text and back around that change, after the attributes are added and dropped.
  An attribute added to such a type cannot be of a type the plan creates: that plan fails and rolls back. PostgreSQL
  cannot change a range type, so one that changes is dropped and created again, with what uses it; the columns that
  hold it, themselves, as its multirange type or through other types and domains, are cast to text and back around
  it, and the indexes and constraints on them dropped and created again. A sequence changes its options in place
  (`ALTER SEQUENCE`), which keeps its current value; it is created before the defaults that call `nextval` on it and
  dropped after them, and takes its owner (`OWNED BY`) once the owning column exists, after losing one that goes. An
  identity column changes in place (`ADD GENERATED`, `SET GENERATED` with its sequence's options, `DROP IDENTITY`),
  which keeps its sequence's current value; a column made an identity column has its sequence set after its greatest
  value (its least, when it counts down), unless the sequence starts beyond it. Comments (`COMMENT ON`) are set once
  their objects exist, changed and removed, and set again on the objects the plan drops and creates again. Privileges
  are granted and revoked (`GRANT`, `REVOKE`) once their objects exist, from those an object has, or from its default
  ones when the plan creates it or creates it again; grants added by hand on the target are revoked.
- **SQLite**: `conn` must be the only connection writing to the database. `Apply` turns `foreign_keys` off outside the
  transaction, as SQLite requires, and restores it. A table gets `ALTER TABLE ... ADD COLUMN` when SQLite allows it;
  any other change rebuilds it with [the procedure SQLite documents](https://www.sqlite.org/lang_altertable.html#otheralter),
  keeping its rows and recreating its indexes and triggers. SQLite has no `ALTER VIEW`: a view that changes is dropped
  and created, and so is a trigger. As SQLite checks every view and trigger when the rebuild renames its table, the
  views that read a table that is rebuilt or dropped, and the views that read those, are dropped first and created
  last, in dependency order; the triggers that name such a table or view are dropped first and created after the
  views. Before committing,
  `Apply` runs `PRAGMA foreign_key_check` and rolls back if the plan increased the number of violations.

### Change kinds

`Change.Kind` tells what a change does without reading SQL: adding, dropping, or changing a table, a column (type,
nullability, default, collation, generation), a primary key, a unique constraint, a `CHECK`, a foreign key, an index,
extended statistics (`AddStatistics`, `DropStatistics`, `ChangeStatistics`; PostgreSQL only), row-level security
(`ChangeRowSecurity`; PostgreSQL only), a policy (`AddPolicy`, `DropPolicy`, `ChangePolicy`; PostgreSQL only), a
rule (`AddRule`, `DropRule`, `ChangeRule`; PostgreSQL only), a collation (`AddCollation`, `DropCollation`,
`ChangeCollation`; PostgreSQL only), an operator (`AddOperator`, `DropOperator`, `ChangeOperator`; PostgreSQL only),
an operator class (`AddOperatorClass`, `DropOperatorClass`, `ChangeOperatorClass`; PostgreSQL only), an operator
family (`AddOperatorFamily`, `DropOperatorFamily`; PostgreSQL only), a text search dictionary or configuration
(`AddTextSearchDictionary`, `DropTextSearchDictionary`, `ChangeTextSearchDictionary`, `AddTextSearchConfiguration`,
`DropTextSearchConfiguration`, `ChangeTextSearchConfiguration`; PostgreSQL only), a domain (`AddDomain`,
`DropDomain`, `ChangeDomainType`, `ChangeDomainCollation`, `ChangeDomainDefault`, `SetDomainNotNull`,
`DropDomainNotNull`, `AddDomainCheck`, `DropDomainCheck`, `ChangeDomainCheck`; PostgreSQL only), a composite type
(`AddType`, `DropType`, `AddTypeAttribute`, `DropTypeAttribute`, `ChangeTypeAttribute`; PostgreSQL only), a range
type (`AddRange`, `DropRange`, `ChangeRange`; PostgreSQL only), a sequence (`AddSequence`, `DropSequence`,
`ChangeSequence`; PostgreSQL only), an identity column (`AddIdentity`, `DropIdentity`, `ChangeIdentity`; PostgreSQL
only), a view (`AddView`, `DropView`, `ChangeView`), a materialized view (`AddMaterializedView`, `DropMaterializedView`,
`ChangeMaterializedView`, which computes its rows again; its indexes have the index kinds; PostgreSQL only), a trigger
on a table or a view (`AddTrigger`, `DropTrigger`, `ChangeTrigger`, and on PostgreSQL `ChangeTriggerEnabled` for
`ENABLE`/`DISABLE`), a function, aggregate or procedure (`AddFunction`, `DropFunction`, `ChangeFunction`; PostgreSQL
only), the comment of any of these (`ChangeComment`, with `Change.Object` naming the object; PostgreSQL only), or
the privileges on a table, a column, a view, a sequence, a function or a type (`ChangePrivileges`, with
`Change.Object` naming the object; PostgreSQL only).
The changes that can fail on existing rows have kinds of their own: adding a `NOT NULL` column without a default
(`AddNotNullColumn`), making a column `NOT NULL` (`SetColumnNotNull`), adding a unique index or making one unique
(`AddUniqueIndex`, `ChangeUniqueIndex`), adding or changing a `CHECK` (`AddCheck`, `ChangeCheck`), adding or
changing an exclusion constraint (`AddExclusion`, `ChangeExclusion`), changing a collation (`ChangeCollation`),
which builds again the unique indexes and the constraints that use it, and making a domain `NOT NULL` or adding or
changing a check of one (`SetDomainNotNull`, `AddDomainCheck`, `ChangeDomainCheck`), and changing the type of an
attribute of a composite type (`ChangeTypeAttribute`) or the definition of a range type (`ChangeRange`).
`Change.Destructive` is true for dropping a table, a column, or an attribute of a composite type.

## What it does not handle

- **Objects other than tables, views, functions, and what belongs to them.** On PostgreSQL: window functions, types of
  the schema's own other than domains, composite and range types (enums, and others), range types with a canonical
  function, partitioned, foreign and inheriting tables, members of an operator family outside its classes
  (`ALTER OPERATOR FAMILY ... ADD`), text search parsers and templates, conversions, and non-default storage,
  compression, statistics targets and options of the columns of materialized views. On SQLite: virtual tables. `Inspect`
  and `Desired` refuse them with an `UnsupportedError`.
  Extensions, and the tables, views, sequences, functions and types they own, are neither read nor refused: create
  them before applying. A view that reads an extension's table is planned like one reading a table of another schema.
- **Renames.** Renaming a table or a column is a drop and an add, so the plan loses the data; `Destructive` reports it.
- **Data migrations.** A change that rows violate (a new `CHECK`, unique index, or `NOT NULL`) fails, and the whole
  plan rolls back. Converting the rows first is the caller's job.
- **Column order.** Columns are compared by name. A column added to an existing table goes last, whatever its place in
  the desired schema.
- **Owners** are not compared, nor the privileges that roles other than an object's owner grant on it. An object the
  plan creates is owned by the role that applies it, but a view or a function created again gets back its owner. A
  view created again does not keep the defaults of its columns.
- **A default, check, generated column, index or trigger that calls a function reading a view** that the plan drops
  and creates again: the plan drops and creates such functions with the views, so the change fails and rolls back.
- **Views and functions of other schemas** that use the managed tables or functions are not dropped around a change:
  PostgreSQL then refuses the change, and the plan rolls back. Nor does the plan know what a PL/pgSQL body or a body
  given as a string reads or calls.
- **SQLite text comparison.** SQLite keeps no canonical form of expressions, so two texts that mean the same, such as a
  reordered `IN` list, differ and rebuild the table: safe, but slow on a big table. SQLite records no dependencies
  either, so a view or a trigger is taken to use every table and view its text names, even where the name is a
  column's: such a view or trigger may be dropped and created with a table it does not use.
- **Several schemas at once.** A PostgreSQL dialect manages the tables of one schema.

## How it is tested

- A case corpus (`internal/cases`) runs every change kind on both dialects, with rows, on every pull request.
- The convergence check of ADR-0023 §2 (`internal/history`) runs on `main`, over every pair of
  consecutive revisions of `my`'s schema history, on SQLite and PostgreSQL 18: the database brought from the old
  revision equals the new revision applied from empty, and a second diff is empty.
- Tests on databases that hold rows cover table rebuilds, `USING` casts, defaults filling existing rows, rollbacks of
  changes that rows violate, and changing a key that foreign keys reference.

## License

MIT

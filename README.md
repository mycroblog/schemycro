# schemycro

[![CI](https://github.com/mycroblog/schemycro/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/mycroblog/schemycro/actions/workflows/ci.yml?query=branch%3Amain)
[![Go Reference](https://pkg.go.dev/badge/github.com/mycroblog/schemycro.svg)](https://pkg.go.dev/github.com/mycroblog/schemycro)
[![Version](https://img.shields.io/github/v/tag/mycroblog/schemycro?sort=semver&label=version)](https://github.com/mycroblog/schemycro/tags)

Declarative schema management for SQLite and PostgreSQL in Go. You write the schema you want as SQL, and schemycro
brings a database to it, without migration files: it inspects the database, diffs it against your schema, plans the
changes, and applies them.

- **The database checks your SQL.** Your schema runs on a scratch database, so you get the database's own errors.
  schemycro then reads both databases back and compares what they hold, not the text you wrote.
- **Each change says what it does.** It has a kind, such as `DropColumn` or `AddUniqueIndex`, so you can refuse
  destructive changes or review risky ones before applying.
- **A plan applies in one transaction.** If any statement fails, nothing changes.
- **No cgo, no driver.** It uses `database/sql`; you pick the driver.

### Is it for you?

schemycro is a Go library, not a command. It suits a Go program that keeps its database's schema in step with its
code, such as an application that brings its database to the schema it ships with when it deploys or starts.

Another tool fits better if you want a command line tool, a migration history to review and replay, data migrations
(schemycro changes the schema and keeps rows, but does not move or transform them), or a database other than SQLite and
PostgreSQL.

## Install

```sh
go get github.com/mycroblog/schemycro
```

## Use

Each dialect package (`sqlite`, `postgres`) implements `schemycro.Dialect`:

```go
d := postgres.New("public") // the schema to manage; or sqlite.New()

desired, err := d.Desired(ctx, dev, ddl) // dev: a scratch connection (see below)
if err != nil { ... }
current, err := d.Inspect(ctx, conn)
if err != nil { ... }
plan, err := d.Plan(current, desired)
if err != nil { ... }
for _, c := range plan.Changes {
	if c.Destructive() {
		return fmt.Errorf("refusing %s", c) // it loses data, such as a dropped column
	}
}
err = d.Apply(ctx, conn, plan)
```

The examples of the [`sqlite`](https://pkg.go.dev/github.com/mycroblog/schemycro/sqlite#example-package) and
[`postgres`](https://pkg.go.dev/github.com/mycroblog/schemycro/postgres#example-package) packages run this from opening
the databases with a driver to `Apply`.

The gallery shows the plans for each case of the test corpus, from the schema before and after to the statements and
what they lock: [SQLite](docs/gallery/sqlite.md), [PostgreSQL](docs/gallery/postgres.md), and
[online plans of PostgreSQL](docs/gallery/postgres-online.md).

`plan.Statements` (and, for an [online plan](#online-plans-postgresql), `plan.AfterCommit`) hold the SQL that `Apply`
runs, so you can print it for a dry run.

If the schema or the database holds something schemycro does not handle (see [Limits](#limits)), `Desired` and
`Inspect` return a `*schemycro.UnsupportedError` that names it. They never skip it silently.

### The scratch database

`Desired` runs your DDL on `dev` and reads the result.

- **PostgreSQL**: `dev` can be any connection where you may create a schema, including the target database itself.
  `Desired` works in a temporary schema, inside a transaction that it rolls back, so it leaves nothing behind. Create
  the extensions your schema needs beforehand, in `public`.
- **SQLite**: `dev` must be an empty database, such as a new in-memory one with a single connection. Register on it the
  functions your schema calls. `Desired` compiles every view, trigger and default, so a typo fails here rather than
  when a row first uses it.

## What it handles

| | SQLite | PostgreSQL |
| --- | :-: | :-: |
| Tables, columns, defaults, generated columns, collations | ✓ | ✓ |
| Primary keys, unique constraints, `CHECK`, foreign keys | ✓ | ✓ |
| Indexes, including partial and expression indexes | ✓ | ✓ |
| Views and triggers | ✓ | ✓ |
| `STRICT` and `WITHOUT ROWID` tables | ✓ | |
| FTS5 virtual tables (see below) | ✓ | |
| Exclusion constraints, table and column options, row-level security, policies, rules, extended statistics | | ✓ |
| Partitioned tables and their partitions (see below) | | ✓ |
| Materialized views, with the storage, compression, statistics target and options of their columns | | ✓ |
| Functions, procedures, aggregates and window functions | | ✓ |
| Sequences (including `serial`) and identity columns | | ✓ |
| Domains, composite types, range types, enum types, base types and shell types | | ✓ |
| Collations, operators, operator classes and families | | ✓ |
| Text search dictionaries and configurations | | ✓ |
| Conversions | | ✓ |
| Comments on all of the above | | ✓ |
| Privileges on tables, columns, views, sequences, functions and types | | ✓ |

## Applying a plan

### What `Apply` guarantees

- **One transaction.** If a statement fails, the whole plan rolls back and the database is as it was. Online plans
  are the exception (see below).
- **Rows are kept.** On PostgreSQL, tables are altered in place and type changes cast the values (`USING`). On SQLite,
  a change that `ALTER TABLE` cannot make rebuilds the table the way
  [SQLite documents](https://www.sqlite.org/lang_altertable.html#otheralter), copying its rows.
- **Sequences keep their values.** Changing a sequence or an identity column does not reset it. A column made an
  identity column starts after its largest value.
- **The result matches your schema.** Inspecting the database after `Apply` and diffing it with the desired schema
  gives no changes.

On SQLite, `conn` must be the only connection writing to the database. `Apply` turns `foreign_keys` off around the
transaction (SQLite requires this to rebuild tables) and turns it back on. Before committing, it runs
`PRAGMA foreign_key_check` and rolls back if the plan added violations.

### Several processes at once

`Apply` does not stop two processes from applying plans at the same time, such as instances of an application that
start together. Each plans from the database as it inspected it, so the plans that run after another one find it
changed: they usually fail and roll back, and nothing promises that they do. Make them take turns, from `Inspect` to
`Apply`:

- **PostgreSQL**: hold a session advisory lock (`pg_advisory_lock`) on the connection you inspect and apply with, as
  the example of the `postgres` package does.
- **SQLite**: `conn` must be the only connection writing to the database (see above), so run them one at a time.

### Online plans (PostgreSQL)

`postgres.New(schema, postgres.Online(lockTimeout))` makes online plans, which keep the tables they change readable
and writable while they run, as far as PostgreSQL allows:

- Every statement fails, rather than waits, when it cannot take a lock within `lockTimeout`, so that it does not
  block the queries queued behind it. Run `Apply` again later.
- Some statements run after the transaction commits, one by one (`Plan.AfterCommit`), because PostgreSQL does not
  allow them in a transaction. If one fails, `Apply` stops: what ran stays. Inspecting and planning again brings
  the database the rest of the way.

What an online plan does differently:

- **Indexes** of tables and materialized views that stay are built with `CREATE INDEX CONCURRENTLY` and dropped with
  `DROP INDEX CONCURRENTLY` after the commit. A primary key or unique constraint added to such a table gets its index
  built that way, then is added with `USING INDEX`. An index stays in the transaction when a foreign key the plan
  adds needs it, when it is the table's replica identity, when it uses a function or collation the plan drops, and
  for a temporal constraint (`WITHOUT OVERLAPS`). A changed index is missing between its drop and its build.
- **Checks and foreign keys** are added `NOT VALID` in the transaction, which does not read the rows, and validated
  with `VALIDATE CONSTRAINT` after the commit, which reads them without blocking writes. If rows break one, `Apply`
  returns the error and the constraint stays `NOT VALID`; once the rows are fixed, the next plan adds it again and
  validates it. A constraint you declare `NOT VALID` or `NOT ENFORCED` stays so.
- **`NOT NULL`** on a column of a table that stays goes through a check: the transaction adds
  `CHECK (c IS NOT NULL) NOT VALID`; after the commit, the check is validated, then `SET NOT NULL`, which PostgreSQL
  proves from the check without reading the rows, drops it. A column that becomes an identity column is set
  `NOT NULL` in the transaction. A primary key comes after its columns are `NOT NULL`.
- An index that a failed concurrent build left invalid is built again by the next plan.

`Apply` gives the connection back its own `search_path` and `lock_timeout`.

### What is changed in place, and what is created again

Some objects cannot be altered, so the plan drops them and creates them again. It also drops and creates again the
objects that depend on them, in dependency order. This matters if other code depends on these objects, or if
rebuilding them is slow.

On PostgreSQL:

| Object | Changed in place | Dropped and created again |
| --- | --- | --- |
| Column | Type, default, `NOT NULL`, collation, generation expression | When its generation changes in a way `SET EXPRESSION`/`DROP EXPRESSION` cannot express, or a generated column reads a column whose type changes |
| View | `CREATE OR REPLACE VIEW`, when its columns stay (new ones go last) | Otherwise, or when what it reads is dropped or changes type |
| Materialized view | Settings of its columns | When it changes, or when the functions or views it uses change (so its rows are computed again) |
| Function, procedure, aggregate | `CREATE OR REPLACE`, when its kind, result type and parameters stay | Otherwise, or when what it uses is dropped or changes type |
| Trigger | Enabled state | When it changes, or when what it uses is dropped or changes type |
| Policy | `ALTER POLICY` | When its command or kind changes, it loses `USING` or `WITH CHECK`, or what it uses is dropped or changes type |
| Rule | `CREATE OR REPLACE RULE` | When its table or view is created again, or what it uses is dropped or changes type |
| Extended statistics | | When it changes, or its columns or functions change |
| Collation | | When it changes: the new one is created, its users move to it, and the old one is dropped |
| Operator, operator class and family | | When it changes, or a function it uses is dropped |
| Text search dictionary, configuration | When its template or parser stays | Otherwise |
| Conversion | | When it changes, or its function is dropped |
| Domain | Default, `NOT NULL`, checks | When its base type or collation changes |
| Composite type | Attributes added, dropped or changing type | |
| Range type | | When it changes, or its canonical function does |
| Base type | Typmod functions, analyze and subscript functions | Otherwise, or when a support function changes |
| Enum type | Labels added, the others kept in order | When a label goes or the order changes, or the plan uses an added label (see below) |
| Sequence, identity column | All options | |

When a function body or a text search object changes in place, the indexes, checks and stored generated columns that
use it are built and computed again, because PostgreSQL does not do this by itself.

Columns that hold a domain, composite type, range type, enum type or base type whose definition changes are cast to
text (or to the domain's base type) and back around the change, so their values are kept.

PostgreSQL refuses to use an enum label in the transaction that adds it. When a definition of your schema holds an
added label as a string literal (a default, a check, a view, a function, and so on), or the plan casts values of
another type to the enum, the plan creates the enum type again instead of adding the label in place.

A range type with a canonical function goes and comes with it, and a base type with its input, output, receive and
send functions: the plan creates the type as a shell, then the functions, then the type. PostgreSQL drops them only
together, with `DROP TYPE ... CASCADE`; the plan checks first that nothing else depends on them, and fails
otherwise. These functions can only be written in C or `internal`, so applying them needs a superuser.

An object created again gets the comments and privileges your schema declares. A view or a function created again
keeps its owner. Any other object the plan creates is owned by the role that runs `Apply`.

On SQLite, a view or a trigger that changes is dropped and created again. Views and triggers that use a table being
rebuilt or dropped are dropped first and created again afterwards. A rebuilt table keeps the rowid of each row.

A virtual table that changes is dropped and created again, and its rows go with it. The tables FTS5 creates to hold
its rows are not read as tables. An FTS5 table with an external content table (`content=`) is filled from that table
when it is created (`'rebuild'`), so that it holds what the triggers that keep it in step expect; a content table
that is rebuilt keeps the rowids it is indexed by. SQLite has no triggers on virtual tables; those on the content
table are read and applied as others.

### Partitioned tables (PostgreSQL)

A partition is described by its partitioned table and its bound. Its columns are those of its partitioned table, and
what it has from its partitioned table (constraints, indexes, triggers) is not compared while it stays a partition:
add a column, an index or a constraint to the partitioned table, and its partitions follow.

- **A new partition** is created with `CREATE TABLE ... PARTITION OF`, with the constraints of its own.
- **A table that becomes a partition** is attached with `ATTACH PARTITION`, which reads its rows to check that they
  fit the bound. It is first given the columns, `NOT NULL` and checks of its partitioned table that it lacks.
  Constraints and indexes that equal what its partitioned table gives it are kept; the others come with the attach.
- **A partition whose bound or partitioned table changes** is detached, changed and attached again.
- **A partition that becomes a table of its own** is detached. It keeps its rows and what it had from its
  partitioned table, which become its own: your schema declares them on the table.
- **A partition that goes** is detached, then dropped. Dropping a partitioned table drops its partitions.
- **A table that becomes partitioned, stops being partitioned or changes its partition key** is dropped and created
  again (`DropTable` and `AddTable`), so its rows are lost. Its partitions are detached from it first and attached
  to the new one, or become tables of their own.

A partition's columns cannot have a default or generation expression, `NOT NULL`, storage, compression, statistics
target or options of their own, and a partition belongs to a partitioned table of the same schema: `Inspect` refuses
others. PostgreSQL builds no index of a partitioned table concurrently, so an online plan builds them in the
transaction.

### Locks

`Apply` runs the plan in one transaction (online plans aside), and every lock a statement takes is held until the
transaction ends.

- **PostgreSQL.** Most statements that change a table (`ALTER TABLE`, `DROP`) take an `ACCESS EXCLUSIVE` lock on it,
  which blocks its reads and writes. A few take a weaker lock that still blocks its writes: `CREATE INDEX` (`SHARE`),
  and `CREATE TRIGGER` and adding a foreign key (`SHARE ROW EXCLUSIVE`, the latter on both tables). A table is
  therefore locked from the first statement that changes it until the commit. Most statements only change the
  catalog and are quick. The exceptions read or rewrite a table in full under its lock, and `Plan.Blocking` lists the
  tables they touch (see [Change kinds](#change-kinds)). A statement waits for its lock as long as the session's
  `lock_timeout` allows, which is forever by default.
- **SQLite.** The transaction takes the database's write lock at its first statement and holds it until the commit.
  Other connections cannot write in the meantime; whether they can read depends on the journal mode (in WAL mode
  they can). `Plan.Blocking` lists the tables that the plan rebuilds or reads in full.

[Online plans](#online-plans-postgresql) shorten the locks on PostgreSQL.

### What can make a plan fail

`Apply` rolls back in these cases:

- **Rows violate the change.** Examples are a new `NOT NULL` column without a default, a new unique index, a new
  `CHECK`, or a partition attached with rows outside its bound. These changes have kinds of their own (see [Change kinds](#change-kinds)), so you can find them before
  applying. Fix the rows first; schemycro does not migrate data.
- **Objects outside the managed schema depend on a changed object.** PostgreSQL refuses to drop or alter it. This
  includes views and functions in other schemas, and a collation still used elsewhere.
- **A default, check, generated column, index or trigger calls a function that reads a view the plan creates
  again.**
- **A new attribute of a composite type that columns hold uses a type the plan creates.**

PostgreSQL checks a PL/pgSQL body only when it runs. A plan can therefore create a function that fails later.

## Change kinds

A `Change` has a `Kind`, the `Table` it belongs to, the `Object` it is about (a column, a constraint, an index, and
so on), and `From` and `To` values. `Destructive()` is true for `DropTable`, `DropColumn`, `DropTypeAttribute`,
`DropVirtualTable` and `ChangeVirtualTable`: the changes that lose data.

| Object | Kinds |
| --- | --- |
| Table | `AddTable`, `DropTable`, `ChangeTableOptions` |
| Partition | `AttachPartition`, `DetachPartition` (`From` and `To` are the partitioned table and the bound) |
| Virtual table (SQLite) | `AddVirtualTable`, `DropVirtualTable`, `ChangeVirtualTable` |
| Column | `AddColumn`, `AddNotNullColumn`, `DropColumn`, `ChangeColumnType`, `SetColumnNotNull`, `DropColumnNotNull`, `ChangeColumnDefault`, `ChangeColumnCollation`, `ChangeColumnGenerated`, `ChangeColumnOptions`, `ChangeColumn` (SQLite) |
| Identity column | `AddIdentity`, `DropIdentity`, `ChangeIdentity` |
| Primary key | `AddPrimaryKey`, `DropPrimaryKey`, `ChangePrimaryKey` |
| Unique constraint | `AddUnique`, `DropUnique`, `ChangeUnique` |
| `CHECK` | `AddCheck`, `DropCheck`, `ChangeCheck` |
| Exclusion constraint | `AddExclusion`, `DropExclusion`, `ChangeExclusion` |
| Foreign key | `AddForeignKey`, `DropForeignKey`, `ChangeForeignKey` |
| Index | `AddIndex`, `AddUniqueIndex`, `DropIndex`, `ChangeIndex`, `ChangeUniqueIndex` |
| View | `AddView`, `DropView`, `ChangeView` |
| Materialized view | `AddMaterializedView`, `DropMaterializedView`, `ChangeMaterializedView`, `ChangeColumnOptions` |
| Trigger | `AddTrigger`, `DropTrigger`, `ChangeTrigger`, `ChangeTriggerEnabled` |
| Function, procedure, aggregate | `AddFunction`, `DropFunction`, `ChangeFunction` |
| Extended statistics | `AddStatistics`, `DropStatistics`, `ChangeStatistics` |
| Row-level security | `ChangeRowSecurity` |
| Policy | `AddPolicy`, `DropPolicy`, `ChangePolicy` |
| Rule | `AddRule`, `DropRule`, `ChangeRule` |
| Collation | `AddCollation`, `DropCollation`, `ChangeCollation` |
| Operator | `AddOperator`, `DropOperator`, `ChangeOperator` |
| Operator class | `AddOperatorClass`, `DropOperatorClass`, `ChangeOperatorClass` |
| Operator family | `AddOperatorFamily`, `DropOperatorFamily` |
| Text search dictionary | `AddTextSearchDictionary`, `DropTextSearchDictionary`, `ChangeTextSearchDictionary` |
| Text search configuration | `AddTextSearchConfiguration`, `DropTextSearchConfiguration`, `ChangeTextSearchConfiguration` |
| Conversion | `AddConversion`, `DropConversion`, `ChangeConversion` |
| Domain | `AddDomain`, `DropDomain`, `ChangeDomainType`, `ChangeDomainCollation`, `ChangeDomainDefault`, `SetDomainNotNull`, `DropDomainNotNull`, `AddDomainCheck`, `DropDomainCheck`, `ChangeDomainCheck` |
| Composite type | `AddType`, `DropType`, `AddTypeAttribute`, `DropTypeAttribute`, `ChangeTypeAttribute` |
| Range type | `AddRange`, `DropRange`, `ChangeRange` |
| Base type, shell type | `AddBaseType`, `DropBaseType`, `ChangeBaseType` |
| Enum type | `AddEnum`, `DropEnum`, `AddEnumValue` (`Object` is the label), `ChangeEnum` |
| Sequence | `AddSequence`, `DropSequence`, `ChangeSequence` |
| Comment | `ChangeComment` (`Object` names the object, such as `table t` or `column t.c`) |
| Privileges | `ChangePrivileges` (`Object` names the object, as for comments) |

`Plan.Blocking` lists the tables and materialized views that the plan rewrites or reads in full while it holds a
lock that blocks writes to them (or reads, for a materialized view it creates again): a column type change, a
rebuilt table (SQLite) or columns cast around a type change (PostgreSQL), a column added with a stored generation
expression, an identity or a default that calls a function, `SET NOT NULL`, `SET LOGGED`/`UNLOGGED`, a check, a
foreign key (both tables) or a domain check validated in the transaction, an index built in the transaction, a
partition attached, a materialized view created again, and the content table of an FTS5 table filled from it
(SQLite). An online plan moves most of these out of the transaction (see above), and they leave the list.

These kinds can fail on existing rows: `AddNotNullColumn`, `SetColumnNotNull`, `AddUniqueIndex`,
`ChangeUniqueIndex`, `AddCheck`, `ChangeCheck`, `AddExclusion`, `AttachPartition`, `ChangeExclusion`, `ChangeCollation`,
`SetDomainNotNull`, `AddDomainCheck`, `ChangeDomainCheck`, `ChangeTypeAttribute`, `ChangeRange`, `ChangeBaseType`
and `ChangeEnum` (when a row holds a label that goes).

## Versions

The library follows semantic versioning. For change kinds, a minor version may add kinds, when it starts to handle
an object or to tell two changes apart; renaming a kind, removing one or changing what it means takes a major
version. A caller that decides by kind, such as one that refuses destructive changes, treats a kind it does not know
as one that can lose data.

`Dialect` is implemented by the packages `sqlite` and `postgres` only, and cannot be implemented outside this
module: a minor version may add methods to it.

The text of definitions (`Def`, and `From` and `To` of a change) is what SQLite or PostgreSQL gives back from its
catalog. It may change with the version of the database or of the library, and is not part of what a version
promises: compare it, show it, but do not parse it.

### Database versions

- **PostgreSQL 17, 18 and 19** are tested on every pull request: the case corpus and the tests of the `postgres`
  package run on each. The convergence check over the schema history of a real application, which every release
  must pass, runs on 18. Features that PostgreSQL 17 lacks, such as virtual generated columns, `WITHOUT OVERLAPS`
  and `NOT ENFORCED`, are tested on 18 and later.
- **PostgreSQL 16 and earlier are not supported.** The library does not check the server's version, so it does not
  refuse them, but `Inspect` fails on them, because it reads catalog columns that PostgreSQL 17 added.
- **A new major version of PostgreSQL** is not supported until a release says so: that release tests it and follows
  what changed in its catalog. Until then, the library does not refuse it, but a new major version may print
  definitions differently, so a plan may report changes on a database that did not change. A minor release can
  change what the catalog holds too: PostgreSQL 17.12, 18.7 and 19.0 added the internal column option
  `pg_attver`, which schemycro 0.3 and later ignore.
- **SQLite**: the tests run on the SQLite that `modernc.org/sqlite` bundles (3.54). `Inspect` needs 3.37 or later,
  which has `PRAGMA table_list`.

## Limits

- **Unsupported objects are refused, not ignored.** On PostgreSQL these are foreign tables, tables with inheritance
  other than partitions, the partitions described above; operator family members outside its classes; and text
  search parsers and templates. On SQLite they are virtual tables of modules other than FTS5.
- **Extensions are left alone.** Their objects are neither read nor refused. Create extensions before applying.
- **Renames are a drop and an add.** Nothing tells a rename from a drop and an add, so renaming a
  table or a column loses its data; `Destructive()` reports the drop.
- **Column order is not kept.** Columns are compared by name, and a new column goes last.
- **Owners are not compared.** Neither are privileges granted by roles other than the object's owner. Privileges
  granted by the owner are compared: a grant added by hand on the target is revoked.
- **One PostgreSQL schema at a time.** A dialect reads and changes the objects of the schema you give it, and
  nothing else.
  - Your schema may use objects of other schemas, written with their schema's name: a type, a function, the table
    a foreign key references. They are neither read nor changed, and appear only in the definitions that name them.
    A plan never creates or drops them, even when nothing in your schema uses them any more.
  - They must exist in the database where `Desired` runs and in the one you apply the plan to.
  - Objects of other schemas that depend on yours can make a plan fail (see
    [What can make a plan fail](#what-can-make-a-plan-fail)).
- **SQLite compares text.** SQLite keeps no canonical form of expressions, so two that mean the same but are written
  differently (such as a reordered `IN` list) count as a change, and the table is rebuilt. This is safe but can be
  slow on a large table.
- **SQLite records no dependencies.** A view or trigger is taken to use every table and view whose name appears in
  its text, so it may be dropped and created again more often than needed.

## How it is tested

- A case corpus (`internal/cases`) runs every change kind on both dialects, with rows, on every pull request.
- A convergence check (`internal/history`) replays the full schema history of a real application on SQLite and
  PostgreSQL 18. For every pair of consecutive revisions, the migrated database must equal the newer revision applied
  from empty, and a second diff must be empty.
- Tests with data cover table rebuilds, type casts, defaults filling existing rows, rollbacks, and changes to keys
  that foreign keys reference.

## License

MIT

# schemycro

Declarative schema management for SQLite and PostgreSQL in Go. You declare the schema you want as SQL.
schemycro brings a database to it without migration files: it inspects, diffs, plans and applies the changes.

- The desired schema is run on a scratch database, so the database parses the SQL. schemycro compares catalogs and never parses SQL into a model of its own.
- It handles tables, columns, indexes (partial ones included), `CHECK`s, foreign keys, collations, generated columns, and SQLite's `STRICT`.
- Every change carries a kind and says whether it loses data, so that a caller can refuse destructive changes.
- It uses `database/sql` and leaves the choice of driver to the caller. It needs no cgo.

It is built for [`my`](https://github.com/mycroblog/my), the ActivityPub server of mycroblog
([ADR-0023](https://github.com/mycroblog/my/blob/main/docs/adr/0023-declarative-schema-management.md)), and it knows nothing about it.

Status: in development; no release yet.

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

## License

MIT

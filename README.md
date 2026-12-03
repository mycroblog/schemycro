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

## License

MIT

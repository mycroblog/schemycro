# AGENTS.md

For coding agents working in this repository.

**schemycro** is a Go library: declarative schema management for SQLite and PostgreSQL. Its first user is
[`my`](https://github.com/mycroblog/my), whose
[ADR-0023](https://github.com/mycroblog/my/blob/main/docs/adr/0023-declarative-schema-management.md) decides what it must do: §2 (scope and release checks), §6 (the lint `my` builds on the change kinds), and §10 (apply).

## Where the truth is

| What | Where |
| --- | --- |
| Tasks | Issues and milestones of `mycroblog/schemycro` |
| What `my` needs | ADR-0023 of `mycroblog/my` |
| The prototype this library grows from | `spike/3653-schema-differ` of `mycroblog/my` ([report](https://github.com/mycroblog/my/issues/3653)) |

## Rules

- The library imports nothing from `my` and knows nothing about it. It depends on `database/sql`; drivers appear only in tests. No cgo.
- **A release must pass both checks** of ADR-0023 §2, on SQLite and PostgreSQL 18:
  - the convergence harness over the schema history of `my`;
  - the harness on databases that hold rows.
- **Never weaken a check to make a change pass** (a lint rule, a test, a harness). Change the code.
- **Build only what an issue asks.** No option, API or document because it might be useful.
- Every exported identifier has a doc comment that says what it does. Comments describe the present; why something changed goes in the commit message and the pull request.
- Code, comments, commit messages and pull request titles are in English. Commits follow Conventional Commits and name their issue (`feat(sqlite): rebuild a table in one transaction (#3)`).
- One branch per issue, `<type>/<issue>-<slug>`. Open a pull request with `gh pr create` and write `Closes #n`. Merge only when CI is green.
- Before pushing, run `go test ./...` and `golangci-lint run`. For PostgreSQL tests, set `SCHEMYCRO_PG_URL` to an empty database you may write to.
- Never commit secrets. Never run a destructive command against a remote resource.

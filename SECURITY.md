# Security policy

## Supported versions

Fixes go into a new patch release of the latest minor version of the latest major version. Upgrade to that release to
get them: a minor version does not break callers (see [Versions](README.md#versions)).

## What the library trusts

schemycro runs SQL on your databases, so it trusts what decides that SQL:

- **Your schema.** `Desired` runs the DDL you give it as it is, with the rights of the connection, and `Apply` runs a
  plan made from it. On PostgreSQL, `Desired` works in a transaction that it rolls back, but that does not sandbox the
  DDL: it can do whatever the role can. Treat the DDL as code, like a migration file.
- **The databases and their roles.** The connections you give it, and the roles that can create objects in the
  managed schema or in `public` (on PostgreSQL, a plan runs with both on its search path).

A vulnerability is a way for something else to change what a plan does. Examples:

- A name or a value that `Inspect` reads back (a table name, a default, a comment) makes a statement of the plan do
  more than the change it belongs to, by breaking out of its quoting.
- A plan changes or drops an object outside the schema it manages, other than as [Limits](README.md#limits) says.

What your DDL or your roles can do, and a plan that loses data without `Destructive()` reporting it, are not
vulnerabilities. Report the second as a bug in a public issue.

## Reporting a vulnerability

Report it privately through GitHub's
[private vulnerability reporting](https://github.com/mycroblog/schemycro/security/advisories/new) (the Security tab,
*Report a vulnerability*). Do not open a public issue or pull request for it.

Say what is affected and how to reproduce it, such as the schema and the database (SQLite or PostgreSQL, and its
version). The report stays private between you and the maintainers until a fix is released and the advisory is
published.

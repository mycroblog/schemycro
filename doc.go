// SPDX-License-Identifier: MIT

// Package schemycro brings a SQLite or PostgreSQL database to a desired schema, declared as SQL,
// without migration files.
//
// The desired schema is run on a scratch database so that the database itself parses it; both
// sides are then read back from the catalog, compared, and the differences are planned as
// statements and applied in one transaction. Every change carries a kind, so that a caller can
// refuse the ones that lose data.
package schemycro

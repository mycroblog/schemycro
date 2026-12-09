// SPDX-License-Identifier: MIT

package schemycro

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mycroblog/schemycro/internal/seal"
)

// Plan is what brings a database from its current schema to the desired one.
type Plan struct {
	// Changes are the changes the plan makes, as Diff lists them.
	Changes []Change
	// Statements are the statements that make the changes, in the order they run, in one
	// transaction.
	Statements []string
	// AfterCommit are, in an online plan of PostgreSQL, the statements that run one by one after
	// the transaction of Statements commits, in order, such as CREATE INDEX CONCURRENTLY, which
	// cannot run in a transaction. Other plans have none. A plan with neither Statements nor
	// AfterCommit changes nothing.
	AfterCommit []string
	// Blocking lists, sorted, the tables and materialized views that stay and that the plan
	// rewrites or reads in full while it holds a lock that blocks writes to them, or for a
	// materialized view that it creates again, reads: for as long as that takes, on a large
	// table. Destructive tells whether a change loses data; Blocking tells what a plan locks.
	Blocking []string
}

// Dialect is what each database supplies. The packages sqlite and postgres implement it, and
// nothing outside this module can: a minor version may add methods to it.
type Dialect interface {
	// Desired runs ddl on the scratch database dev and inspects the tables it creates. The
	// dialect documents what dev must be and how it cleans up.
	Desired(ctx context.Context, dev *sql.Conn, ddl string) (*Schema, error)
	// Inspect reads the current schema of the database conn is connected to. It returns an
	// *UnsupportedError for a schema object the library does not handle.
	Inspect(ctx context.Context, conn *sql.Conn) (*Schema, error)
	// Diff lists the changes that turn current into desired, sorted by table, then by object,
	// then by kind, so that the order does not depend on the order of the catalog. Tables,
	// views and columns are matched by name, functions by signature, constraints by
	// Constraint.Key, and indexes and triggers by name within their table or view. A table
	// that is added or dropped is one change, without its columns, constraints, indexes or
	// triggers, and so is a view or a materialized view. A view or a materialized view changes
	// when its query or its options do, and a function or a trigger when its definition does.
	Diff(current, desired *Schema) []Change
	// Plan returns the changes that turn current into desired and the statements that make
	// them.
	Plan(current, desired *Schema) (*Plan, error)
	// Apply runs the statements of p on conn in one transaction, which it rolls back if any
	// statement fails; then, once it commits, those of p.AfterCommit, one by one, stopping at
	// the first that fails.
	Apply(ctx context.Context, conn *sql.Conn, p *Plan) error
	// Sealed does nothing. Its argument, which no other module can name, keeps Dialect from
	// being implemented outside this one.
	Sealed(seal.Token)
}

// UnsupportedError reports a schema object that the library does not handle, such as a foreign
// table.
type UnsupportedError struct {
	// Kind is what the object is, such as "foreign table" or "text search parser".
	Kind string
	// Name is the object's name, qualified by its table where it belongs to one.
	Name string
}

// Error describes the object.
func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("schemycro: %s %s is not supported", e.Kind, e.Name)
}

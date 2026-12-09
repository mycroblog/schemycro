// SPDX-License-Identifier: MIT

package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib" // the driver; any PostgreSQL driver for database/sql works

	"github.com/mycroblog/schemycro/postgres"
)

// appSchema is the schema the application wants in the PostgreSQL schema app, as SQL.
const appSchema = `
CREATE TABLE users (
	id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	email text NOT NULL UNIQUE,
	created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX users_created_at ON users (created_at);
`

func Example() {
	if err := migrate(context.Background(), os.Getenv("DATABASE_URL")); err != nil {
		log.Fatal(err)
	}
}

// migrate brings the schema app of the database at url to appSchema, and refuses to if that
// would lose data.
func migrate(ctx context.Context, url string) error {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	// Other processes may migrate the same database at the same time, such as instances of the
	// application that start together. A session advisory lock makes them take turns, so that
	// each plans from what the previous one left.
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtext('migrate app'))"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock(hashtext('migrate app'))") //nolint:errcheck // closing the connection releases it too

	if _, err := conn.ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS app"); err != nil {
		return err
	}
	d := postgres.New("app")
	// The database itself serves as the scratch database: Desired works in a temporary schema,
	// in a transaction that it rolls back.
	desired, err := d.Desired(ctx, conn, appSchema)
	if err != nil {
		return err
	}
	current, err := d.Inspect(ctx, conn)
	if err != nil {
		return err
	}
	plan, err := d.Plan(current, desired)
	if err != nil {
		return err
	}
	for _, c := range plan.Changes {
		if c.Destructive() {
			return fmt.Errorf("refusing %s", c)
		}
	}
	return d.Apply(ctx, conn, plan)
}

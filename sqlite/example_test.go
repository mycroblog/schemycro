// SPDX-License-Identifier: MIT

package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"log"

	_ "modernc.org/sqlite" // the driver; any SQLite driver for database/sql works

	"github.com/mycroblog/schemycro/sqlite"
)

// schema is the schema the application wants, as SQL.
const schema = `
CREATE TABLE users (
	id INTEGER PRIMARY KEY,
	email TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX users_name ON users (name);
`

func Example() {
	// The database to bring to schema. Here it is a new in-memory one that holds an older
	// schema and a row; an application opens its database file.
	db, err := openSQLite("file::memory:")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`
		CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE);
		INSERT INTO users (email) VALUES ('ada@example.com');`); err != nil {
		log.Panic(err)
	}

	if err := upgrade(context.Background(), db); err != nil {
		log.Panic(err)
	}

	var email, name string
	if err := db.QueryRow("SELECT email, name FROM users").Scan(&email, &name); err != nil {
		log.Panic(err)
	}
	fmt.Printf("%s %q\n", email, name)
	// Output:
	// add column users name
	// add index users users_name
	// ada@example.com ""
}

// upgrade brings db to schema, printing each change, and refuses to if that would lose data.
func upgrade(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	// The scratch database that Desired runs schema on: a new, empty in-memory database.
	scratch, err := openSQLite("file::memory:")
	if err != nil {
		return err
	}
	defer func() { _ = scratch.Close() }()
	dev, err := scratch.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = dev.Close() }()

	d := sqlite.New()
	desired, err := d.Desired(ctx, dev, schema)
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
		fmt.Println(c.Kind, c.Table, c.Object)
	}
	return d.Apply(ctx, conn, plan)
}

// openSQLite opens the SQLite database named by dsn with a single connection: an in-memory
// database lives in its connection, and Apply needs to be the only one writing.
func openSQLite(dsn string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

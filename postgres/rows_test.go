// SPDX-License-Identifier: MIT

package postgres_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/postgres"
)

// The checks on databases that hold rows (ADR-0023 §2 of mycroblog/my).

// rowsOf returns the rows of query in schema, each as its columns joined by "|".
func rowsOf(t *testing.T, c *sql.Conn, schema, query string) []string {
	t.Helper()
	tx, err := c.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), "SET LOCAL search_path TO "+schema); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, v := range vals {
			if v.Valid {
				s = append(s, v.String)
			} else {
				s = append(s, "NULL")
			}
		}
		out = append(out, strings.Join(s, "|"))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	return out
}

// run runs query in schema and commits it.
func run(t *testing.T, c *sql.Conn, schema, query string) error {
	t.Helper()
	tx, err := c.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), "SET LOCAL search_path TO "+schema); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), query); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

func wantRows(t *testing.T, c *sql.Conn, schema, query string, want ...string) {
	t.Helper()
	if got := rowsOf(t, c, schema, query); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", query, got, want)
	}
}

// applyTo plans and applies the schema to on the schema of d, and checks the result.
func applyTo(t *testing.T, c *sql.Conn, d *postgres.Dialect, to string) *schemycro.Plan {
	t.Helper()
	ctx := t.Context()
	des, err := d.Desired(ctx, c, to)
	if err != nil {
		t.Fatalf("desired: %v", err)
	}
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	t.Logf("plan:\n%s", strings.Join(p.Statements, ";\n"))
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("apply: %v", err)
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if again := d.Diff(after, des); len(again) > 0 {
		t.Errorf("second diff: %v", again)
	}
	return p
}

func TestRowsTypeChangeConvertsValues(t *testing.T) {
	c := conn(t)
	name := schema(t, c, `
		CREATE TABLE deliveries (
		  id integer PRIMARY KEY,
		  status_code text DEFAULT '200',
		  attempts smallint NOT NULL,
		  sent_at text,
		  ok integer
		);
		INSERT INTO deliveries VALUES
		  (1, '200', 1, '2026-12-03 10:00:00+00', 1),
		  (2, '503', 3, NULL, 0),
		  (3, NULL, 32000, '2026-12-03 11:30:00+00', NULL)`)
	d := postgres.New(name)
	applyTo(t, c, d, `
		CREATE TABLE deliveries (
		  id bigint PRIMARY KEY,
		  status_code integer DEFAULT 200,
		  attempts bigint NOT NULL,
		  sent_at timestamp with time zone,
		  ok boolean
		)`)
	wantRows(t, c, name, `SELECT id, status_code + 1, attempts * 100000, extract(epoch FROM sent_at)::bigint, ok, pg_typeof(id) FROM deliveries ORDER BY id`,
		"1|201|100000|1796292000|true|bigint",
		"2|504|300000|NULL|false|bigint",
		"3|NULL|3200000000|1796297400|NULL|bigint")
	if err := run(t, c, name, "INSERT INTO deliveries (id, attempts) VALUES (4, 1)"); err != nil {
		t.Fatal(err)
	}
	wantRows(t, c, name, "SELECT status_code FROM deliveries WHERE id = 4", "200")
}

func TestRowsAddNotNullColumnWithDefault(t *testing.T) {
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id text PRIMARY KEY); INSERT INTO t VALUES ('a'), ('b')`)
	applyTo(t, c, postgres.New(name), `
		CREATE TABLE t (id text PRIMARY KEY, n integer NOT NULL DEFAULT 7, at timestamptz NOT NULL DEFAULT '2026-01-01 00:00:00+00')`)
	wantRows(t, c, name, "SELECT id, n, extract(epoch FROM at)::bigint FROM t ORDER BY id", "a|7|1767225600", "b|7|1767225600")
}

func TestRowsViolatingChangesRollBack(t *testing.T) {
	const from = `
		CREATE TABLE t (id text PRIMARY KEY, n integer, code text);
		CREATE TABLE kept (id text PRIMARY KEY);
		INSERT INTO t VALUES ('a', -1, 'x'), ('b', NULL, 'x');
		INSERT INTO kept VALUES ('k')`
	for _, tc := range []struct{ name, to string }{
		{"check", `CREATE TABLE t (id text PRIMARY KEY, n integer CHECK (n IS NULL OR n > 0), code text)`},
		{"unique index", `CREATE TABLE t (id text PRIMARY KEY, n integer, code text); CREATE UNIQUE INDEX t_code ON t (code)`},
		{"not null", `CREATE TABLE t (id text PRIMARY KEY, n integer NOT NULL, code text)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			c := conn(t)
			name := schema(t, c, from)
			d := postgres.New(name)
			// The plan also adds a table and an index, and drops a table: none of it may stay.
			des, err := d.Desired(ctx, c, tc.to+`; CREATE TABLE added (id text PRIMARY KEY, t_id text REFERENCES t (id)); CREATE INDEX added_t_id ON added (t_id)`)
			if err != nil {
				t.Fatal(err)
			}
			before, err := d.Inspect(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			p, err := d.Plan(before, des)
			if err != nil {
				t.Fatal(err)
			}
			if err := d.Apply(ctx, c, p); err == nil {
				t.Fatal("Apply succeeded on rows that violate the change")
			}
			after, err := d.Inspect(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			if diff := d.Diff(before, after); len(diff) > 0 {
				t.Errorf("a failed apply changed the schema: %v", diff)
			}
			wantRows(t, c, name, "SELECT id, n, code FROM t ORDER BY id", "a|-1|x", "b|NULL|x")
			wantRows(t, c, name, "SELECT id FROM kept", "k")
		})
	}
}

func TestRowsReferencedPrimaryKeyChange(t *testing.T) {
	c := conn(t)
	name := schema(t, c, `
		CREATE TABLE accounts (id integer PRIMARY KEY, handle text NOT NULL CONSTRAINT accounts_handle_key UNIQUE);
		CREATE TABLE statuses (
		  id integer PRIMARY KEY,
		  account_id integer NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
		  account_handle text REFERENCES accounts (handle),
		  reply_to integer REFERENCES statuses (id)
		);
		INSERT INTO accounts VALUES (1, 'alice'), (2, 'bob'), (3, 'carol');
		INSERT INTO statuses VALUES (10, 1, 'alice', NULL), (11, 2, 'bob', 10), (12, 1, NULL, 11), (13, 3, NULL, NULL)`)
	// The primary key of accounts changes (it includes handle, and its column changes type), and
	// so does the unique constraint on handle: the foreign keys from statuses that reference
	// them go before the change and come back after it.
	p := applyTo(t, c, postgres.New(name), `
		CREATE TABLE accounts (
		  id bigint NOT NULL, handle text NOT NULL,
		  CONSTRAINT accounts_pkey PRIMARY KEY (id) INCLUDE (handle),
		  CONSTRAINT accounts_handle_key UNIQUE NULLS NOT DISTINCT (handle)
		);
		CREATE TABLE statuses (
		  id bigint PRIMARY KEY,
		  account_id bigint NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
		  account_handle text REFERENCES accounts (handle),
		  reply_to bigint REFERENCES statuses (id)
		)`)
	for _, k := range []schemycro.ChangeKind{schemycro.ChangePrimaryKey, schemycro.ChangeUnique, schemycro.ChangeColumnType} {
		if !slices.ContainsFunc(p.Changes, func(c schemycro.Change) bool { return c.Kind == k && c.Table == "accounts" }) {
			t.Errorf("no change of kind %q on accounts: %v", k, p.Changes)
		}
	}
	wantRows(t, c, name, "SELECT s.id, a.handle, s.reply_to FROM statuses s JOIN accounts a ON a.id = s.account_id ORDER BY s.id",
		"10|alice|NULL", "11|bob|10", "12|alice|11", "13|carol|NULL")
	wantRows(t, c, name, `SELECT conname, convalidated FROM pg_constraint WHERE conrelid = 'statuses'::regclass AND contype = 'f' ORDER BY conname`,
		"statuses_account_handle_fkey|true", "statuses_account_id_fkey|true", "statuses_reply_to_fkey|true")
	// The references hold: the cascade works and a missing account is refused.
	if err := run(t, c, name, "DELETE FROM accounts WHERE id = 3"); err != nil {
		t.Fatal(err)
	}
	wantRows(t, c, name, "SELECT id FROM statuses ORDER BY id", "10", "11", "12")
	if err := run(t, c, name, "DELETE FROM accounts WHERE id = 2"); err == nil {
		t.Error("the foreign key on the handle of accounts is not enforced after the change")
	}
	if err := run(t, c, name, "INSERT INTO statuses (id, account_id) VALUES (99, 42)"); err == nil {
		t.Error("the foreign key to accounts is not enforced after the change")
	}
}

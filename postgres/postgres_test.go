// SPDX-License-Identifier: MIT

package postgres_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/postgres"
)

// conn returns a connection to the database of SCHEMYCRO_PG_URL, or skips the test.
func conn(t *testing.T) *sql.Conn {
	t.Helper()
	url := os.Getenv("SCHEMYCRO_PG_URL")
	if url == "" {
		t.Skip("SCHEMYCRO_PG_URL is not set")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	c, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
	})
	return c
}

// schema creates a schema with a unique name holding ddl, and drops it when the test ends.
func schema(t *testing.T, c *sql.Conn, ddl string) string {
	t.Helper()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "test_" + hex.EncodeToString(b)
	exec(t, c, "CREATE SCHEMA "+name)
	t.Cleanup(func() {
		_, _ = c.ExecContext(context.WithoutCancel(t.Context()), "DROP SCHEMA "+name+" CASCADE")
	})
	if ddl != "" {
		exec(t, c, "SET search_path TO "+name+", public; "+ddl+"; RESET search_path")
	}
	return name
}

func exec(t *testing.T, c *sql.Conn, query string) {
	t.Helper()
	if _, err := c.ExecContext(t.Context(), query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// noScratchSchemas fails the test if a schema that Desired creates remains.
func noScratchSchemas(t *testing.T, c *sql.Conn) {
	t.Helper()
	var n int
	if err := c.QueryRowContext(t.Context(), "SELECT count(*) FROM pg_namespace WHERE nspname LIKE 'schemycro\\_%'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d scratch schemas remain", n)
	}
}

// converge applies the plan from the schema of from to that of to, and checks the result.
func converge(t *testing.T, from, to string, kinds ...schemycro.ChangeKind) *schemycro.Plan {
	t.Helper()
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, from))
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
	for _, k := range kinds {
		if !slices.ContainsFunc(p.Changes, func(c schemycro.Change) bool { return c.Kind == k }) {
			t.Errorf("no change of kind %q in %v", k, p.Changes)
		}
	}
	t.Logf("plan:\n%s", strings.Join(p.Statements, ";\n"))
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("apply: %v", err)
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("inspect after: %v", err)
	}
	if again := d.Diff(after, des); len(again) > 0 {
		t.Errorf("second diff: %v\nplan:\n%s", again, strings.Join(p.Statements, ";\n"))
	}
	fresh, err := postgres.New(schema(t, c, to)).Inspect(ctx, c)
	if err != nil {
		t.Fatalf("inspect fresh: %v", err)
	}
	if diff := schemycro.Diff(after, fresh); len(diff) > 0 {
		t.Errorf("differs from the schema created from empty: %v", diff)
	}
	noScratchSchemas(t, c)
	return p
}

func TestReferencedKeyChange(t *testing.T) {
	p := converge(t,
		`CREATE TABLE p (id integer PRIMARY KEY, code text CONSTRAINT p_code_key UNIQUE);
		 CREATE TABLE c (id integer PRIMARY KEY, p_id integer REFERENCES p (id), p_code text REFERENCES p (code),
		   parent integer REFERENCES c (id))`,
		`CREATE TABLE p (id bigint, code text, CONSTRAINT p_pkey PRIMARY KEY (id), CONSTRAINT p_code_key UNIQUE (code, id));
		 CREATE UNIQUE INDEX p_code ON p (code);
		 CREATE TABLE c (id bigint PRIMARY KEY, p_id bigint REFERENCES p (id), p_code text REFERENCES p (code),
		   parent bigint REFERENCES c (id))`,
		schemycro.ChangeUnique, schemycro.ChangeColumnType)
	alters := 0
	for _, s := range p.Statements {
		if strings.HasPrefix(s, `ALTER TABLE "p"`) && !strings.Contains(s, "FOREIGN KEY") {
			alters++
		}
	}
	if alters != 1 {
		t.Errorf("%d ALTER TABLE statements for p, want 1:\n%s", alters, strings.Join(p.Statements, ";\n"))
	}
}

func TestDesiredCleansUp(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	if _, err := d.Desired(ctx, c, "CREATE TABLE t (id text PRIMARY KEY); CREATE TABLE t (id text)"); err == nil {
		t.Fatal("Desired accepted invalid DDL")
	}
	noScratchSchemas(t, c)
	s, err := d.Desired(ctx, c, "CREATE TABLE t (id text PRIMARY KEY)")
	if err != nil {
		t.Fatal(err)
	}
	if s.Table("t") == nil {
		t.Errorf("Desired = %+v, want a table t", s)
	}
	noScratchSchemas(t, c)
	var path string
	if err := c.QueryRowContext(ctx, "SHOW search_path").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if path != `"$user", public` {
		t.Errorf("search_path = %q after Desired", path)
	}
}

func TestFailingApplyChangesNothing(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id text PRIMARY KEY, n integer); INSERT INTO t VALUES ('a', -1)`)
	d := postgres.New(name)
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id text PRIMARY KEY, n integer CHECK (n > 0), m text); CREATE TABLE u (id text)`)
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
		t.Fatal("Apply succeeded on a row that violates the new CHECK")
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if diff := schemycro.Diff(before, after); len(diff) > 0 {
		t.Errorf("a failed apply changed the schema: %v", diff)
	}
	noScratchSchemas(t, c)
}

func TestUnsupported(t *testing.T) {
	for _, tc := range []struct{ kind, name, ddl string }{
		{"identity column", "t.id", "CREATE TABLE t (id integer GENERATED ALWAYS AS IDENTITY)"},
		{"sequence", "t_id_seq", "CREATE TABLE t (id serial)"},
		{"materialized view", "v", "CREATE MATERIALIZED VIEW v AS SELECT 1 AS one"},
		{"trigger", "t.tg", "CREATE TABLE t (id text); CREATE FUNCTION public.schemycro_test_noop() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'; CREATE TRIGGER tg BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION public.schemycro_test_noop()"},
		{"enum", "mood", "CREATE TYPE mood AS ENUM ('ok')"},
		{"domain", "positive", "CREATE DOMAIN positive AS integer CHECK (VALUE > 0)"},
		{"type", "pair", "CREATE TYPE pair AS (a integer, b integer)"},
		{"partitioned table", "t", "CREATE TABLE t (id integer) PARTITION BY RANGE (id)"},
		{"exclusion constraint", "t.t_r_excl", "CREATE TABLE t (r int4range, EXCLUDE USING gist (r WITH &&))"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx := t.Context()
			c := conn(t)
			d := postgres.New(schema(t, c, ""))
			_, err := d.Desired(ctx, c, tc.ddl)
			var u *schemycro.UnsupportedError
			if !errors.As(err, &u) || u.Kind != tc.kind || u.Name != tc.name {
				t.Errorf("Desired: %v, want %s %s unsupported", err, tc.kind, tc.name)
			}
			noScratchSchemas(t, c)
			_, err = postgres.New(schema(t, c, tc.ddl)).Inspect(ctx, c)
			if !errors.As(err, &u) || u.Kind != tc.kind || u.Name != tc.name {
				t.Errorf("Inspect: %v, want %s %s unsupported", err, tc.kind, tc.name)
			}
			_, _ = c.ExecContext(context.WithoutCancel(ctx), "DROP FUNCTION IF EXISTS public.schemycro_test_noop() CASCADE")
		})
	}
}

func TestDropTablesThatReferenceEachOther(t *testing.T) {
	converge(t,
		`CREATE TABLE base (id text PRIMARY KEY, code text CONSTRAINT base_code_key UNIQUE);
		 CREATE TABLE b_parent (id text PRIMARY KEY, a_child_id text);
		 CREATE TABLE a_child (id text PRIMARY KEY, parent_id text REFERENCES b_parent (id), base_code text REFERENCES base (code));
		 ALTER TABLE b_parent ADD CONSTRAINT b_parent_a_child_id_fkey FOREIGN KEY (a_child_id) REFERENCES a_child (id);
		 INSERT INTO base VALUES ('a', 'x');
		 INSERT INTO b_parent VALUES ('p', NULL);
		 INSERT INTO a_child VALUES ('c', 'p', 'x');
		 UPDATE b_parent SET a_child_id = 'c'`,
		`CREATE TABLE base (id text PRIMARY KEY)`,
		schemycro.DropTable, schemycro.DropUnique, schemycro.DropColumn)
}

func TestTypeChangeUnderGeneratedColumns(t *testing.T) {
	p := converge(t,
		`CREATE TABLE t (
		   id text PRIMARY KEY,
		   n text CONSTRAINT t_n_check CHECK (n <> ''),
		   other text,
		   stored integer GENERATED ALWAYS AS (length(n)) STORED,
		   virtual integer GENERATED ALWAYS AS (length(n)) VIRTUAL,
		   unrelated integer GENERATED ALWAYS AS (length(other)) STORED
		 );
		 CREATE INDEX t_stored ON t (stored);
		 INSERT INTO t (id, n, other) VALUES ('a', 'abc', 'xy')`,
		`CREATE TABLE t (
		   id text PRIMARY KEY,
		   n varchar(20) CONSTRAINT t_n_check CHECK (n <> ''),
		   other text,
		   stored integer GENERATED ALWAYS AS (length(n)) STORED,
		   virtual integer GENERATED ALWAYS AS (length(n)) VIRTUAL,
		   unrelated integer GENERATED ALWAYS AS (length(other)) STORED
		 );
		 CREATE INDEX t_stored ON t (stored)`,
		schemycro.ChangeColumnType, schemycro.ChangeColumnGenerated)
	for _, s := range p.Statements {
		if strings.Contains(s, `DROP COLUMN "unrelated"`) {
			t.Errorf("a generated column that does not read the changed column is dropped:\n%s", s)
		}
	}
}

func TestRecreatedViewKeepsPrivilegesAndComment(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	// The owner's TRUNCATE is revoked, so that restoring the owner's default privileges would
	// show.
	name := schema(t, c, `CREATE TABLE t (id text PRIMARY KEY, b text);
CREATE VIEW v AS SELECT id, b FROM t;
GRANT SELECT ON v TO PUBLIC;
REVOKE TRUNCATE ON v FROM CURRENT_USER;
COMMENT ON VIEW v IS 'it''s v'`)
	// The privileges are compared as a set: their order in relacl has no meaning.
	state := func() string {
		t.Helper()
		var s string
		err := c.QueryRowContext(ctx, `
SELECT concat_ws(' | ', (SELECT string_agg(a::text, ',' ORDER BY a::text) FROM unnest(relacl) a),
  pg_get_userbyid(relowner), obj_description(oid, 'pg_class'))
FROM pg_class WHERE relname = 'v' AND relnamespace = $1::regnamespace`, name).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	d := postgres.New(name)
	// Renaming a column of the view makes the plan drop it and create it again.
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id text PRIMARY KEY, b text);
CREATE VIEW v AS SELECT id, b AS body FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Statements, `DROP VIEW "v"`) {
		t.Fatalf("the plan does not drop the view:\n%s", strings.Join(p.Statements, ";\n"))
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatal(err)
	}
	if after := state(); after != before {
		t.Errorf("after the plan: %s, want %s\nplan:\n%s", after, before, strings.Join(p.Statements, ";\n"))
	}
}

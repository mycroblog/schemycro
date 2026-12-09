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
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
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

// since skips the test on a PostgreSQL earlier than the major version major, whose syntax it
// uses.
func since(t *testing.T, c *sql.Conn, major int) {
	t.Helper()
	var version int
	if err := c.QueryRowContext(t.Context(), "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version < major*10000 {
		t.Skipf("needs PostgreSQL %d", major)
	}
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
	if left := diff.Changes(after, fresh); len(left) > 0 {
		t.Errorf("differs from the schema created from empty: %v", left)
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
	if left := diff.Changes(before, after); len(left) > 0 {
		t.Errorf("a failed apply changed the schema: %v", left)
	}
	noScratchSchemas(t, c)
}

func TestEnumGainsLabelsInPlace(t *testing.T) {
	p := converge(t,
		`CREATE TYPE mood AS ENUM ('sad', 'ok'); CREATE TYPE blank AS ENUM ();
		 CREATE TYPE pair AS (x text); CREATE DOMAIN d AS text;
		 CREATE TABLE t (id integer PRIMARY KEY, m mood, n blank, p pair, v d, c text); CREATE INDEX t_m ON t (m);
		 CREATE VIEW v AS SELECT m FROM t; INSERT INTO t VALUES (1, 'ok', NULL, ROW('x'), 'x', 'x')`,
		`CREATE TYPE mood AS ENUM ('awful', 'sad', 'meh', 'ok', 'happy'); CREATE TYPE blank AS ENUM ('one', 'two');
		 CREATE TYPE pair AS (x varchar(5)); CREATE DOMAIN d AS varchar(5);
		 CREATE TABLE t (id integer PRIMARY KEY, m mood, n blank, p pair, v d, c varchar(5)); CREATE INDEX t_m ON t (m);
		 CREATE VIEW v AS SELECT m FROM t`,
		schemycro.AddEnumValue)
	want := []string{
		`ALTER TYPE "blank" ADD VALUE 'one'`,
		`ALTER TYPE "blank" ADD VALUE 'two' AFTER 'one'`,
		`ALTER TYPE "mood" ADD VALUE 'awful' BEFORE 'sad'`,
		`ALTER TYPE "mood" ADD VALUE 'meh' AFTER 'sad'`,
		`ALTER TYPE "mood" ADD VALUE 'happy' AFTER 'ok'`,
	}
	// A column, the composite type and the domain change their types, but hold neither enum type.
	var got []string
	for _, s := range p.Statements {
		if strings.Contains(s, `"mood"`) || strings.Contains(s, `"blank"`) {
			got = append(got, s)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("plan:\n%s\nwant, on the enum types:\n%s", strings.Join(p.Statements, ";\n"), strings.Join(want, ";\n"))
	}
}

// TestEnumGainsALabelThatACastUses casts values that hold a label an enum type gains to it: of a
// column, of an attribute of a composite type, and of a domain, whose type changes. PostgreSQL
// refuses a label in the transaction that adds it, so the plan creates the types again.
func TestEnumGainsALabelThatACastUses(t *testing.T) {
	converge(t,
		`CREATE TYPE e1 AS ENUM ('a'); CREATE TYPE e2 AS ENUM ('a'); CREATE TYPE e3 AS ENUM ('a');
		 CREATE TYPE pair AS (x text); CREATE DOMAIN d AS text;
		 CREATE TABLE t (id integer PRIMARY KEY, c text, p pair, v d, o1 e1, o2 e2, o3 e3);
		 INSERT INTO t VALUES (1, 'b', ROW('b'), 'b', 'a', 'a', 'a')`,
		`CREATE TYPE e1 AS ENUM ('a', 'b'); CREATE TYPE e2 AS ENUM ('a', 'b'); CREATE TYPE e3 AS ENUM ('a', 'b');
		 CREATE TYPE pair AS (x e2); CREATE DOMAIN d AS e3;
		 CREATE TABLE t (id integer PRIMARY KEY, c e1, p pair, v d, o1 e1, o2 e2, o3 e3)`,
		schemycro.AddEnumValue, schemycro.ChangeColumnType, schemycro.ChangeTypeAttribute, schemycro.ChangeDomainType)
}

func TestEnumLabelHeldByARow(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TYPE mood AS ENUM ('sad', 'ok');
		CREATE TABLE t (id integer PRIMARY KEY, m mood); INSERT INTO t VALUES (1, 'sad')`)
	d := postgres.New(name)
	des, err := d.Desired(ctx, c, `CREATE TYPE mood AS ENUM ('ok', 'happy');
		CREATE TABLE t (id integer PRIMARY KEY, m mood)`)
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
		t.Fatalf("Apply succeeded while a row holds a label that goes:\n%s", strings.Join(p.Statements, ";\n"))
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if left := diff.Changes(before, after); len(left) > 0 {
		t.Errorf("a failed apply changed the schema: %v", left)
	}
	var m string
	if err := c.QueryRowContext(ctx, "SELECT m::text FROM "+name+".t").Scan(&m); err != nil {
		t.Fatal(err)
	}
	if m != "sad" {
		t.Errorf("the row holds %q after a failed apply, want sad", m)
	}
}

// TestRangeWithCanonicalFunctionUsedElsewhere changes a range type with a canonical function
// that a column of another schema holds: the plan fails, instead of dropping the column with the
// type, and changes nothing.
func TestRangeWithCanonicalFunctionUsedElsewhere(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := `CREATE TYPE ir;
		CREATE FUNCTION ir_canon(ir) RETURNS ir LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
		CREATE TYPE ir AS RANGE (SUBTYPE = integer, CANONICAL = ir_canon)`
	name := schema(t, c, ddl)
	other := schema(t, c, "CREATE TABLE elsewhere (r "+name+".ir); INSERT INTO elsewhere VALUES ('[1,2]')")
	d := postgres.New(name)
	des, err := d.Desired(ctx, c, strings.Replace(ddl, "CANONICAL = ir_canon", "CANONICAL = ir_canon, SUBTYPE_DIFF = int4range_subdiff", 1))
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
	err = d.Apply(ctx, c, p)
	if err == nil || !strings.Contains(err.Error(), "other objects depend on type ir") {
		t.Fatalf("Apply = %v, want an error naming type ir", err)
	}
	var r string
	if err := c.QueryRowContext(ctx, "SELECT r::text FROM "+other+".elsewhere").Scan(&r); err != nil {
		t.Fatal(err)
	}
	if r != "[1,3)" {
		t.Errorf("the column of the other schema holds %q, want [1,3)", r)
	}
}

// partitionColumn is the DDL of a partitioned table and its partition, which TestUnsupported
// gives a column setting of the partition's own.
const partitionColumn = "CREATE TABLE p (a integer, b integer DEFAULT 1, c text) PARTITION BY RANGE (a); " +
	"CREATE TABLE p1 PARTITION OF p FOR VALUES FROM (0) TO (10); "

func TestUnsupported(t *testing.T) {
	for _, tc := range []struct{ kind, name, ddl string }{
		{"partition column", "p1.b", partitionColumn + "ALTER TABLE p1 ALTER b SET DEFAULT 2"},
		{"partition column", "p1.g", "CREATE TABLE p (a integer, g integer GENERATED ALWAYS AS (a * 2) STORED) PARTITION BY RANGE (a); " +
			"CREATE TABLE p1 (a integer, g integer GENERATED ALWAYS AS (a * 3) STORED); ALTER TABLE p ATTACH PARTITION p1 FOR VALUES FROM (0) TO (10)"},
		{"partition column", "p1.b", partitionColumn + "ALTER TABLE p1 ALTER b SET NOT NULL"},
		{"partition column", "p1.c", partitionColumn + "ALTER TABLE p1 ALTER c SET STORAGE external"},
		{"partition column", "p1.c", partitionColumn + "ALTER TABLE p1 ALTER c SET COMPRESSION pglz"},
		{"partition column", "p1.b", partitionColumn + "ALTER TABLE p1 ALTER b SET STATISTICS 50"},
		{"partition column", "p1.b", partitionColumn + "ALTER TABLE p1 ALTER b SET (n_distinct = 5)"},
		{"operator family member", "f", "CREATE OPERATOR FAMILY f USING btree; ALTER OPERATOR FAMILY f USING btree ADD OPERATOR 1 < (integer, bigint)"},
		{"text search parser", "prs", "CREATE TEXT SEARCH PARSER prs (START = prsd_start, GETTOKEN = prsd_nexttoken, END = prsd_end, LEXTYPES = prsd_lextype)"},
		{"text search template", "tmpl", "CREATE TEXT SEARCH TEMPLATE tmpl (LEXIZE = dsimple_lexize)"},
		{"table inheritance", "child", "CREATE TABLE parent (a integer); CREATE TABLE child (b integer) INHERITS (parent)"},
	} {
		t.Run(tc.kind+" "+tc.name, func(t *testing.T) {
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
		})
	}
}

func TestPartitionOfATableOfAnotherSchema(t *testing.T) {
	c := conn(t)
	other := schema(t, c, "CREATE TABLE p (a integer) PARTITION BY RANGE (a)")
	name := schema(t, c, "CREATE TABLE p1 PARTITION OF "+other+".p FOR VALUES FROM (0) TO (10)")
	_, err := postgres.New(name).Inspect(t.Context(), c)
	var u *schemycro.UnsupportedError
	if !errors.As(err, &u) || u.Kind != "partition of a table of another schema" || u.Name != "p1" {
		t.Errorf("Inspect: %v, want partition of a table of another schema p1 unsupported", err)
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
	since(t, conn(t), 18)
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
CREATE VIEW v AS SELECT id, b AS body FROM t;
GRANT SELECT ON v TO PUBLIC;
REVOKE TRUNCATE ON v FROM CURRENT_USER;
COMMENT ON VIEW v IS 'it''s v'`)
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

func TestRecreatedFunctionKeepsPrivilegesAndComment(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql AS 'SELECT x';
REVOKE EXECUTE ON FUNCTION f(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION f(integer) TO CURRENT_USER WITH GRANT OPTION;
COMMENT ON FUNCTION f(integer) IS 'it''s f'`)
	// The privileges are compared as a set: their order in proacl has no meaning.
	state := func() string {
		t.Helper()
		var s string
		err := c.QueryRowContext(ctx, `
SELECT concat_ws(' | ', (SELECT string_agg(a::text, ',' ORDER BY a::text) FROM unnest(proacl) a),
  pg_get_userbyid(proowner), obj_description(oid, 'pg_proc'))
FROM pg_proc WHERE proname = 'f' AND pronamespace = $1::regnamespace`, name).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	d := postgres.New(name)
	// Changing the return type makes the plan drop the function and create it again.
	des, err := d.Desired(ctx, c, `CREATE FUNCTION f(x integer) RETURNS bigint LANGUAGE sql AS 'SELECT x';
REVOKE EXECUTE ON FUNCTION f(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION f(integer) TO CURRENT_USER WITH GRANT OPTION;
COMMENT ON FUNCTION f(integer) IS 'it''s f'`)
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
	if !slices.Contains(p.Statements, `DROP ROUTINE "f"(integer)`) {
		t.Fatalf("the plan does not drop the function:\n%s", strings.Join(p.Statements, ";\n"))
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatal(err)
	}
	if after := state(); after != before {
		t.Errorf("after the plan: %s, want %s\nplan:\n%s", after, before, strings.Join(p.Statements, ";\n"))
	}
}

func TestFunctionBodyChangeComputesAgain(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	// t has a stored generated column that calls f; u, which the plan does not rebuild, has a
	// check and an index that call it.
	from := `CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 2';
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, g integer GENERATED ALWAYS AS (f(a)) STORED);
CREATE TABLE u (id text PRIMARY KEY, a integer NOT NULL, CONSTRAINT u_check CHECK (f(a) < 100));
CREATE INDEX u_f ON u (f(a))`
	name := schema(t, c, from+`;
INSERT INTO t (id, a) VALUES ('x', 10);
INSERT INTO u (id, a) VALUES ('x', 10)`)
	d := postgres.New(name)
	plan := func(ddl string) *schemycro.Plan {
		t.Helper()
		des, err := d.Desired(ctx, c, ddl)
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
		return p
	}

	// A body the row violates: the check runs again and the plan fails.
	p := plan(strings.Replace(from, "x * 2", "x * 20", 1))
	if err := d.Apply(ctx, c, p); err == nil {
		t.Fatalf("the plan applied a body the row violates:\n%s", strings.Join(p.Statements, ";\n"))
	}

	p = plan(strings.Replace(from, "x * 2", "x * 3", 1))
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatal(err)
	}
	var g, found int
	if err := c.QueryRowContext(ctx, `SELECT g FROM `+name+`.t`).Scan(&g); err != nil {
		t.Fatal(err)
	}
	// The lookup goes through the index.
	exec(t, c, "SET enable_seqscan = off")
	defer exec(t, c, "RESET enable_seqscan")
	err := c.QueryRowContext(ctx, `SELECT count(*) FROM `+name+`.u WHERE `+name+`.f(a) = 30`).Scan(&found)
	if err != nil {
		t.Fatal(err)
	}
	if g != 30 || found != 1 {
		t.Errorf("g = %d, index finds %d rows; want 30 and 1\nplan:\n%s", g, found, strings.Join(p.Statements, ";\n"))
	}
}

func TestMaterializedViewRowsComputedAgain(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	table := `CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL);
CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 2'`
	views := `CREATE MATERIALIZED VIEW by_function AS SELECT id, f(a) AS v FROM t;
CREATE MATERIALIZED VIEW by_query AS SELECT id, a + 1 AS v FROM t;
CREATE MATERIALIZED VIEW indexed AS SELECT id, a FROM t;
CREATE INDEX indexed_f ON indexed (f(a))`
	// The row is there before the materialized views, which hold it.
	name := schema(t, c, table+`;
INSERT INTO t VALUES ('x', 10);
`+views)
	d := postgres.New(name)
	des, err := d.Desired(ctx, c, strings.NewReplacer("x * 2", "x * 3", "a + 1", "a + 2").Replace(table+";\n"+views))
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
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatal(err)
	}
	for view, want := range map[string]int{"by_function": 30, "by_query": 12} {
		var got int
		if err := c.QueryRowContext(ctx, `SELECT v FROM `+name+`.`+view).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s holds %d, want %d\nplan:\n%s", view, got, want, strings.Join(p.Statements, ";\n"))
		}
	}
	// The index of indexed, which does not call f itself, is built again: the lookup goes
	// through it.
	exec(t, c, "SET enable_seqscan = off")
	defer exec(t, c, "RESET enable_seqscan")
	var found int
	err = c.QueryRowContext(ctx, `SELECT count(*) FROM `+name+`.indexed WHERE `+name+`.f(a) = 30`).Scan(&found)
	if err != nil {
		t.Fatal(err)
	}
	if found != 1 {
		t.Errorf("the index of indexed finds %d rows, want 1\nplan:\n%s", found, strings.Join(p.Statements, ";\n"))
	}
}

func TestRecreatedMaterializedViewKeepsPrivilegesAndComment(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id text PRIMARY KEY, b text);
CREATE MATERIALIZED VIEW m AS SELECT id, b FROM t;
GRANT SELECT ON m TO PUBLIC;
REVOKE TRUNCATE ON m FROM CURRENT_USER;
COMMENT ON MATERIALIZED VIEW m IS 'it''s m'`)
	// The privileges are compared as a set: their order in relacl has no meaning.
	state := func() string {
		t.Helper()
		var s string
		err := c.QueryRowContext(ctx, `
SELECT concat_ws(' | ', (SELECT string_agg(a::text, ',' ORDER BY a::text) FROM unnest(relacl) a),
  pg_get_userbyid(relowner), obj_description(oid, 'pg_class'))
FROM pg_class WHERE relname = 'm' AND relnamespace = $1::regnamespace`, name).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	d := postgres.New(name)
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id text PRIMARY KEY, b text);
CREATE MATERIALIZED VIEW m AS SELECT id, b AS body FROM t;
GRANT SELECT ON m TO PUBLIC;
REVOKE TRUNCATE ON m FROM CURRENT_USER;
COMMENT ON MATERIALIZED VIEW m IS 'it''s m'`)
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
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatal(err)
	}
	if after := state(); after != before {
		t.Errorf("after the plan: %s, want %s\nplan:\n%s", after, before, strings.Join(p.Statements, ";\n"))
	}
}

func TestExtensionMembersAreLeftOut(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	// seg creates functions, a type, operators, operator classes and families.
	name := schema(t, c, "")
	exec(t, c, "CREATE EXTENSION seg SCHEMA "+name)
	t.Cleanup(func() { _, _ = c.ExecContext(context.WithoutCancel(ctx), "DROP EXTENSION IF EXISTS seg") })
	s, err := postgres.New(name).Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if len(s.Functions) != 0 {
		t.Errorf("Inspect read %d functions of the extension", len(s.Functions))
	}
}

func TestRulesAreReadApartFromTheirView(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer, n integer);
CREATE TABLE log (id integer, n integer);
CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x';
CREATE VIEW v AS SELECT id FROM t;
CREATE RULE r AS ON INSERT TO v DO INSTEAD INSERT INTO log VALUES (f(NEW.id), 0)`)
	s, err := postgres.New(name).Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	v := s.View("v")
	if want := []schemycro.Use{{Relation: "t", Column: "id"}}; !slices.Equal(v.Uses, want) || len(v.DependsOn) != 0 {
		t.Errorf("view v uses %v and calls %v, want %v and nothing", v.Uses, v.DependsOn, want)
	}
	if len(v.Rules) != 1 || !slices.Contains(v.Rules[0].Uses, schemycro.Use{Relation: "log", Column: "id"}) ||
		!slices.Equal(v.Rules[0].DependsOn, []string{"f(integer)"}) {
		t.Fatalf("the rules of v are %d, want r using log.id and calling f(integer)", len(v.Rules))
	}
}

func TestIndexOnOperatorClassIsBuiltAgain(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(body string) string {
		return `CREATE FUNCTION abs_cmp(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS '` + body + `';
CREATE FUNCTION abs_lt(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(a) < abs(b)';
CREATE OPERATOR <<< (FUNCTION = abs_lt, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR CLASS abs_ops FOR TYPE integer USING btree AS OPERATOR 1 <<<, FUNCTION 1 abs_cmp(integer, integer);
CREATE TABLE t (a integer);
CREATE INDEX t_a ON t (a abs_ops)`
	}
	name := schema(t, c, ddl("SELECT sign(abs(a) - abs(b))::integer"))
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), ddl("SELECT sign(abs(b) - abs(a))::integer"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// The class stays, but the order its support function gives changes: the index is built
	// again.
	if !slices.Contains(p.Statements, `DROP INDEX "t_a"`) {
		t.Errorf("the plan does not build t_a again:\n%s", strings.Join(p.Statements, ";\n"))
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}

func TestTextSearchChangesComputeAgain(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(stem string) string {
		return `CREATE TEXT SEARCH DICTIONARY stem (` + stem + `);
CREATE TEXT SEARCH CONFIGURATION docs (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION docs ADD MAPPING FOR asciiword WITH stem;
CREATE TABLE t (body text, words tsvector GENERATED ALWAYS AS (to_tsvector('docs', body)) STORED);
CREATE INDEX t_body ON t USING gin (to_tsvector('docs', body))`
	}
	name := schema(t, c, ddl("TEMPLATE = snowball, language = 'english', stopwords = 'english'"))
	exec(t, c, "INSERT INTO "+name+".t (body) VALUES ('the dogs')")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), ddl("TEMPLATE = snowball, language = 'english'"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// The dictionary changes in place, which changes what docs makes of a text: the index is
	// built again and the stored generated column computed again.
	if !slices.Contains(p.Statements, `DROP INDEX "t_body"`) {
		t.Errorf("the plan does not build t_body again:\n%s", strings.Join(p.Statements, ";\n"))
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var words string
	if err := c.QueryRowContext(ctx, "SELECT words::text FROM "+name+".t").Scan(&words); err != nil {
		t.Fatal(err)
	}
	if want := "'dog':2 'the':1"; words != want {
		t.Errorf("t.words is %s, want %s", words, want)
	}
}

func TestDomainChangesInPlace(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(domain string) string {
		return domain + "; CREATE TABLE t (n note)"
	}
	name := schema(t, c, ddl("CREATE DOMAIN note AS text DEFAULT 'a' CHECK (VALUE <> '')"))
	exec(t, c, "INSERT INTO "+name+".t VALUES ('hello')")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), ddl("CREATE DOMAIN note AS text DEFAULT 'b' NOT NULL CHECK (VALUE <> 'x')"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// The base type stays: the domain changes in place, and its column is left alone.
	for _, stmt := range p.Statements {
		if !strings.HasPrefix(stmt, `ALTER DOMAIN "note" `) {
			t.Errorf("the plan runs %s; want only ALTER DOMAIN", stmt)
		}
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
}

func TestCompositeTypeRowsAreKept(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(pt string) string {
		return "CREATE TYPE pt AS (" + pt + `); CREATE TYPE bounds AS (lo pt, hi pt);
CREATE TABLE t (p pt, ps pt[], b bounds)`
	}
	name := schema(t, c, ddl("x integer, y integer, label text"))
	exec(t, c, "SET search_path TO "+name+"; INSERT INTO t VALUES (ROW(1, 2, 'a'), ARRAY[ROW(3, 4, 'b')::pt], "+
		"ROW(ROW(5, 6, 'c')::pt, ROW(7, 8, 'd')::pt)::bounds); RESET search_path")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), ddl("x bigint, y integer, z integer"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var row string
	if err := c.QueryRowContext(ctx, "SELECT p::text || ' ' || ps::text || ' ' || b::text FROM "+name+".t").Scan(&row); err != nil {
		t.Fatal(err)
	}
	if want := `(1,2,) {"(3,4,)"} ("(5,6,)","(7,8,)")`; row != want {
		t.Errorf("the row is %s, want %s", row, want)
	}
}

func TestRangeTypeChanges(t *testing.T) {
	const fn = "CREATE FUNCTION d(a text, b text) RETURNS double precision LANGUAGE sql IMMUTABLE AS 'SELECT 0::double precision'; "
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	cur, err := d.Desired(ctx, c, fn+"CREATE TYPE r AS RANGE (SUBTYPE = text)")
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	for _, opts := range []string{
		"SUBTYPE = varchar", "SUBTYPE = text, SUBTYPE_OPCLASS = text_pattern_ops", `SUBTYPE = text, COLLATION = "C"`,
		"SUBTYPE = text, SUBTYPE_DIFF = d", "SUBTYPE = text, MULTIRANGE_TYPE_NAME = rs",
	} {
		des, err := d.Desired(ctx, c, fn+"CREATE TYPE r AS RANGE ("+opts+")")
		if err != nil {
			t.Fatalf("Desired: %v", err)
		}
		changes := diff.Changes(cur, des)
		if len(changes) != 1 || changes[0].Kind != schemycro.ChangeRange {
			t.Errorf("%s: Diff = %v, want a change of the range type", opts, changes)
		}
	}
}

func TestBaseTypeRowsAreKept(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(storage string) string {
		return `CREATE TYPE word;
CREATE FUNCTION word_in(cstring) RETURNS word LANGUAGE internal IMMUTABLE STRICT AS 'textin';
CREATE FUNCTION word_out(word) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'textout';
CREATE TYPE word (INPUT = word_in, OUTPUT = word_out, LIKE = text` + storage + `);
CREATE DOMAIN short AS word;
CREATE TABLE t (w word, ws word[], s short)`
	}
	name := schema(t, c, ddl(""))
	exec(t, c, "INSERT INTO "+name+".t VALUES ('a b', '{x,\"y z\"}', 'c')")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), ddl(", STORAGE = main"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var row string
	if err := c.QueryRowContext(ctx, "SELECT w::text || ' ' || ws::text || ' ' || s::text FROM "+name+".t").Scan(&row); err != nil {
		t.Fatal(err)
	}
	if want := `a b {x,"y z"} c`; row != want {
		t.Errorf("the row is %s, want %s", row, want)
	}
	var storage string
	if err := c.QueryRowContext(ctx, "SELECT attstorage::text FROM pg_attribute WHERE attrelid = '"+name+".t'::regclass AND attname = 'w'").Scan(&storage); err != nil {
		t.Fatal(err)
	}
	if storage != "m" {
		t.Errorf("the storage of w is %s, want m (main)", storage)
	}
}

// TestBaseTypeChangesInPlace sets what ALTER TYPE can set, and creates the type again when a
// support function changes.
func TestBaseTypeChangesInPlace(t *testing.T) {
	ddl := func(typmod, cost string) string {
		return `CREATE TYPE tag;
CREATE FUNCTION tag_in(cstring) RETURNS tag LANGUAGE internal IMMUTABLE STRICT` + cost + ` AS 'textin';
CREATE FUNCTION tag_out(tag) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'textout';
CREATE TYPE tag (INPUT = tag_in, OUTPUT = tag_out, LIKE = text` + typmod + `);
CREATE TABLE t (g tag)`
	}
	both := ", TYPMOD_IN = varchartypmodin, TYPMOD_OUT = varchartypmodout"
	for _, tc := range []struct{ from, to, want string }{
		{ddl("", ""), ddl(", TYPMOD_IN = varchartypmodin", ""), `ALTER TYPE "tag" SET (TYPMOD_IN = varchartypmodin)`},
		{ddl(both, ""), ddl(", TYPMOD_IN = varchartypmodin", ""), `ALTER TYPE "tag" SET (TYPMOD_OUT = NONE)`},
	} {
		p := converge(t, tc.from, tc.to, schemycro.ChangeBaseType)
		if len(p.Statements) != 1 || p.Statements[0] != tc.want {
			t.Errorf("plan:\n%s\nwant %s", strings.Join(p.Statements, ";\n"), tc.want)
		}
	}
	p := converge(t, ddl("", ""), ddl("", " COST 2"), schemycro.ChangeBaseType)
	if !slices.ContainsFunc(p.Statements, func(s string) bool { return strings.Contains(s, `DROP TYPE "tag" CASCADE`) }) {
		t.Errorf("a change of a support function does not create the type again:\n%s", strings.Join(p.Statements, ";\n"))
	}
}

func TestRangeTypeRowsAreKept(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	ddl := func(span string) string {
		return "CREATE TYPE span AS RANGE (SUBTYPE = integer" + span + `);
CREATE TABLE t (s span, ss span[], m span_multirange, CONSTRAINT t_s EXCLUDE USING gist (s WITH &&))`
	}
	name := schema(t, c, ddl(""))
	exec(t, c, "INSERT INTO "+name+".t VALUES ('[1,5)', '{\"[2,3)\"}', '{[1,2),[4,6)}')")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), "CREATE FUNCTION span_diff(a integer, b integer) RETURNS double precision "+
		"LANGUAGE sql IMMUTABLE AS 'SELECT (a - b)::double precision'; "+ddl(", SUBTYPE_DIFF = span_diff"))
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var row string
	if err := c.QueryRowContext(ctx, "SELECT s::text || ' ' || ss::text || ' ' || m::text FROM "+name+".t").Scan(&row); err != nil {
		t.Fatal(err)
	}
	if want := `[1,5) {"[2,3)"} {[1,2),[4,6)}`; row != want {
		t.Errorf("the row is %s, want %s", row, want)
	}
}

func TestAggregateChanges(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	const (
		plain = "CREATE AGGREGATE a(integer) (SFUNC = int4pl, STYPE = integer"
		rank  = `CREATE AGGREGATE a(VARIADIC "any" ORDER BY VARIADIC "any") (SFUNC = ordered_set_transition_multi, ` +
			"STYPE = internal, FINALFUNC = rank_final, FINALFUNC_EXTRA"
	)
	for _, tc := range []struct{ from, to string }{
		{plain + ")", plain + ", SSPACE = 100)"},
		{plain + ")", plain + ", INITCOND = '0')"},
		{plain + ")", plain + ", FINALFUNC = int4abs)"},
		{plain + ")", plain + ", FINALFUNC_MODIFY = SHAREABLE)"},
		{plain + ")", plain + ", MSFUNC = int4pl, MINVFUNC = int4mi, MSTYPE = integer)"},
		{plain + ")", plain + ", SORTOP = >)"},
		{plain + ")", plain + ", PARALLEL = SAFE)"},
		{rank + ")", rank + ", HYPOTHETICAL)"},
	} {
		cur, err := d.Desired(ctx, c, tc.from)
		if err != nil {
			t.Fatalf("Desired: %v", err)
		}
		des, err := d.Desired(ctx, c, tc.to)
		if err != nil {
			t.Fatalf("Desired: %v", err)
		}
		changes := diff.Changes(cur, des)
		if len(changes) != 1 || changes[0].Kind != schemycro.ChangeFunction {
			t.Errorf("%s: Diff = %v, want a change of the aggregate", tc.to, changes)
		}
	}
}

func TestCommentsAreRead(t *testing.T) {
	const ddl = `CREATE TABLE t (id integer PRIMARY KEY, a text, b integer, CONSTRAINT t_b CHECK (b > 0));
CREATE INDEX t_a ON t (a);
CREATE VIEW v AS SELECT id, a FROM t;
CREATE MATERIALIZED VIEW m AS SELECT id, a FROM t;
CREATE INDEX m_id ON m (id);
CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql AS 'SELECT x';
CREATE FUNCTION g() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
CREATE TRIGGER tg BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION g();
CREATE POLICY p ON t USING (true);
CREATE RULE r AS ON DELETE TO v DO INSTEAD NOTHING;
CREATE STATISTICS st (dependencies) ON a, b FROM t;
CREATE COLLATION co FROM "C";
CREATE FUNCTION eq3(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT a = b';
CREATE OPERATOR === (LEFTARG = integer, RIGHTARG = integer, FUNCTION = eq3);
CREATE OPERATOR FAMILY fam USING hash;
CREATE OPERATOR CLASS cls FOR TYPE integer USING btree AS OPERATOR 1 <, FUNCTION 1 btint4cmp(integer, integer);
CREATE TEXT SEARCH DICTIONARY dict (TEMPLATE = simple);
CREATE TEXT SEARCH CONFIGURATION cfg (PARSER = default);
CREATE DOMAIN pos AS integer CONSTRAINT pos_check CHECK (VALUE > 0);
CREATE TYPE pt AS (x integer, y integer);
CREATE TYPE span AS RANGE (SUBTYPE = integer);
CREATE TYPE word;
CREATE FUNCTION word_in(cstring) RETURNS word LANGUAGE internal IMMUTABLE STRICT AS 'textin';
CREATE FUNCTION word_out(word) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'textout';
CREATE TYPE word (INPUT = word_in, OUTPUT = word_out, LIKE = text);
CREATE TYPE shell;
CREATE CONVERSION conv FOR 'UTF8' TO 'LATIN1' FROM utf8_to_iso8859_1;
CREATE SEQUENCE seq;`
	targets := map[string]string{
		"table t": "TABLE t", "column t.a": "COLUMN t.a", "constraint t.t_b": "CONSTRAINT t_b ON t",
		"index t_a": "INDEX t_a", "view v": "VIEW v", "column v.id": "COLUMN v.id",
		"materialized view m": "MATERIALIZED VIEW m", "column m.a": "COLUMN m.a", "index m_id": "INDEX m_id",
		"f(integer)": "FUNCTION f(integer)", "trigger t.tg": "TRIGGER tg ON t", "policy t.p": "POLICY p ON t",
		"rule v.r": "RULE r ON v", "statistics st": "STATISTICS st", "collation co": "COLLATION co",
		"operator ===(integer, integer)":   "OPERATOR === (integer, integer)",
		"operator class cls USING btree()": "OPERATOR CLASS cls USING btree",
		"operator family fam USING hash()": "OPERATOR FAMILY fam USING hash",
		"text search dictionary dict()":    "TEXT SEARCH DICTIONARY dict",
		"text search configuration cfg()":  "TEXT SEARCH CONFIGURATION cfg",
		"domain pos()":                     "DOMAIN pos", "constraint pos.pos_check": "CONSTRAINT pos_check ON DOMAIN pos",
		"type pt()": "TYPE pt", "column pt.x": "COLUMN pt.x", "range span()": "TYPE span",
		"sequence seq()": "SEQUENCE seq", "base type word()": "TYPE word", "word_in(cstring)": "FUNCTION word_in(cstring)",
		"base type shell()": "TYPE shell", "conversion conv()": "CONVERSION conv",
	}
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	cur, err := d.Desired(ctx, c, ddl)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	commented := ddl
	for key, target := range targets {
		commented += ";\nCOMMENT ON " + target + " IS '" + key + "'"
	}
	des, err := d.Desired(ctx, c, commented)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	read := map[string]string{}
	for _, ch := range diff.Changes(cur, des) {
		if ch.Kind == schemycro.ChangeComment && ch.From == "" {
			read[ch.Object] = ch.To
		}
	}
	for key := range targets {
		if read[key] != key {
			t.Errorf("the comment on %s is read as %q", key, read[key])
		}
	}
	if len(read) != len(targets) {
		t.Errorf("%d comments are read, want %d: %v", len(read), len(targets), read)
	}
}

func TestSequenceChanges(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	const table = "CREATE TABLE t (a integer, b integer); "
	cur, err := d.Desired(ctx, c, table+"CREATE SEQUENCE s")
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	for _, opts := range []string{
		"AS integer", "INCREMENT BY 2", "MINVALUE 0", "MAXVALUE 100", "START WITH 3", "CACHE 4", "CYCLE",
		"OWNED BY t.a",
	} {
		des, err := d.Desired(ctx, c, table+"CREATE SEQUENCE s "+opts)
		if err != nil {
			t.Fatalf("Desired: %v", err)
		}
		changes := diff.Changes(cur, des)
		if len(changes) != 1 || changes[0].Kind != schemycro.ChangeSequence {
			t.Errorf("%s: Diff = %v, want a change of the sequence", opts, changes)
		}
	}
}

func TestSequenceValueIsKept(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, "CREATE TABLE t (id serial, n integer); CREATE SEQUENCE s")
	exec(t, c, "SET search_path TO "+name+"; INSERT INTO t (n) VALUES (1), (2); SELECT nextval('s'); RESET search_path")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), "CREATE TABLE t (id serial, n integer, m integer); "+
		"CREATE SEQUENCE s AS integer INCREMENT BY 5 CACHE 2 START WITH 7; ALTER SEQUENCE s OWNED BY t.m")
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var id, next int
	if err := c.QueryRowContext(ctx, "SELECT nextval('"+name+".t_id_seq'), nextval('"+name+".s')").Scan(&id, &next); err != nil {
		t.Fatal(err)
	}
	// t_id_seq gave 1 and 2, s gave 1 and now steps by 5.
	if id != 3 || next != 6 {
		t.Errorf("the next values are %d and %d, want 3 and 6", id, next)
	}
}

func TestIdentityInsertsFollow(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, "CREATE TABLE a (id integer, n integer); CREATE TABLE b (id integer GENERATED ALWAYS AS IDENTITY, n integer); "+
		"CREATE TABLE s (id integer, n integer); CREATE TABLE down (id integer, n integer)")
	exec(t, c, "SET search_path TO "+name+"; INSERT INTO a VALUES (5, 1), (9, 2); INSERT INTO b (n) VALUES (1), (2); "+
		"INSERT INTO s VALUES (5, 1); INSERT INTO down VALUES (-5, 1), (-9, 2); RESET search_path")
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	des, err := d.Desired(ctx, conn(t), "CREATE TABLE a (id integer GENERATED ALWAYS AS IDENTITY, n integer); "+
		"CREATE TABLE b (id integer GENERATED BY DEFAULT AS IDENTITY (INCREMENT BY 10), n integer); "+
		"CREATE TABLE s (id integer GENERATED ALWAYS AS IDENTITY (START WITH 100), n integer); "+
		"CREATE TABLE down (id integer GENERATED ALWAYS AS IDENTITY (INCREMENT BY -1 MAXVALUE -1 START WITH -1), n integer)")
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// a held 5 and 9; b's sequence gave 1 and 2, and now steps by 10; s held 5, before where
	// its sequence starts; down held -5 and -9, and counts down.
	for table, want := range map[string]int{"a": 10, "b": 12, "s": 100, "down": -10} {
		var id int
		if err := c.QueryRowContext(ctx, "INSERT INTO "+name+"."+table+" (n) VALUES (3) RETURNING id").Scan(&id); err != nil {
			t.Fatal(err)
		}
		if id != want {
			t.Errorf("the new id of %s is %d, want %d", table, id, want)
		}
	}
}

func TestExtensionRelationsAreLeftOut(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE e (id integer PRIMARY KEY, a text);
CREATE INDEX e_a ON e (a);
CREATE SEQUENCE es;
CREATE VIEW ev AS SELECT id FROM e;
CREATE VIEW v AS SELECT a FROM e`)
	exec(t, c, "CREATE EXTENSION seg SCHEMA "+name)
	t.Cleanup(func() { _, _ = c.ExecContext(context.WithoutCancel(ctx), "DROP EXTENSION IF EXISTS seg") })
	for _, member := range []string{"TABLE e", "SEQUENCE es", "VIEW ev"} {
		exec(t, c, "ALTER EXTENSION seg ADD "+strings.Replace(member, " ", " "+name+".", 1))
	}
	d := postgres.New(name)
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if len(cur.Tables) != 0 || len(cur.Views) != 1 || cur.Views[0].Name != "v" {
		t.Fatalf("Inspect read %d tables and the views %v, want only v", len(cur.Tables), cur.Views)
	}
	// A plan that drops the view reading the extension's table leaves the table.
	p, err := d.Plan(cur, &schemycro.Schema{Name: name})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("Apply %q: %v", p.Statements, err)
	}
	var n int
	if err := c.QueryRowContext(ctx, "SELECT count(*) FROM "+name+".e").Scan(&n); err != nil {
		t.Errorf("the extension's table: %v", err)
	}
}

func TestOnlineApplyStopsAfterCommit(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer PRIMARY KEY)`)
	d := postgres.New(name, postgres.Online(time.Second))
	exec(t, c, "SET lock_timeout = 1234")
	var path string
	if err := c.QueryRowContext(ctx, "SHOW search_path").Scan(&path); err != nil {
		t.Fatal(err)
	}
	p := &schemycro.Plan{
		Statements:  []string{"ALTER TABLE t ADD COLUMN a integer"},
		AfterCommit: []string{"CREATE INDEX CONCURRENTLY t_b ON t (b)", "CREATE INDEX CONCURRENTLY t_a ON t (a)"},
	}
	kept := func() {
		t.Helper()
		var after, timeout string
		if err := c.QueryRowContext(ctx, "SELECT current_setting('search_path'), current_setting('lock_timeout')").Scan(&after, &timeout); err != nil {
			t.Fatal(err)
		}
		if after != path || timeout != "1234ms" {
			t.Errorf("settings after Apply: search_path %q, lock_timeout %q; want %q, 1234ms", after, timeout, path)
		}
	}
	if err := d.Apply(ctx, c, p); err == nil || !strings.Contains(err.Error(), "t_b") {
		t.Fatalf("Apply = %v, want the failure of t_b", err)
	}
	kept()
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if tbl := cur.Table("t"); tbl.Column("a") == nil || tbl.Index("t_a") != nil {
		t.Fatalf("after the failure: column a %v, index t_a %v; want the column and no index", tbl.Column("a"), tbl.Index("t_a"))
	}
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer PRIMARY KEY, a integer); CREATE INDEX t_a ON t (a)`)
	if err != nil {
		t.Fatal(err)
	}
	again, err := d.Plan(cur, des)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(ctx, c, again); err != nil {
		t.Fatal(err)
	}
	cur, err = d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d.Diff(cur, des); len(diff) > 0 {
		t.Errorf("did not converge: %v", diff)
	}
	if err := d.Apply(ctx, c, &schemycro.Plan{AfterCommit: []string{"DROP INDEX CONCURRENTLY t_a"}}); err != nil {
		t.Fatal(err)
	}
	kept()
}

func TestOnlineApplyFailsOnALock(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer PRIMARY KEY)`)
	d := postgres.New(name, postgres.Online(100*time.Millisecond))
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer PRIMARY KEY, a integer)`)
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
	holder := conn(t)
	exec(t, holder, "BEGIN")
	exec(t, holder, "LOCK TABLE "+name+".t IN ACCESS SHARE MODE")
	t.Cleanup(func() { _, _ = holder.ExecContext(context.WithoutCancel(ctx), "ROLLBACK") })
	start := time.Now()
	err = d.Apply(ctx, c, p)
	if err == nil || !strings.Contains(err.Error(), "55P03") {
		t.Fatalf("Apply = %v, want lock_timeout (55P03)", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Apply waited %v for the lock", took)
	}
	exec(t, holder, "ROLLBACK")
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if left := diff.Changes(before, after); len(left) > 0 {
		t.Errorf("a failed apply changed the schema: %v", left)
	}
}

func TestOnlinePlanBuildsIndexesAfterTheCommit(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer PRIMARY KEY, a integer, b integer); CREATE INDEX t_b ON t (b)`)
	d := postgres.New(name, postgres.Online(time.Second))
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer PRIMARY KEY, a integer UNIQUE, b integer);
CREATE INDEX t_a ON t (a); CREATE TABLE u (id integer PRIMARY KEY, x integer); CREATE INDEX u_x ON u (x)`)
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
	tx := strings.Join(p.Statements, ";\n")
	for _, s := range []string{"t_a", "t_b", "t_a_key"} {
		if strings.Contains(tx, s) {
			t.Errorf("the transaction touches %s:\n%s", s, tx)
		}
	}
	if !strings.Contains(tx, "CREATE INDEX u_x") {
		t.Errorf("the index of the new table u is not built in the transaction:\n%s", tx)
	}
	want := []string{
		`DROP INDEX CONCURRENTLY IF EXISTS "t_b"`,
		"CREATE INDEX CONCURRENTLY t_a ON t USING btree (a)",
		"CREATE UNIQUE INDEX CONCURRENTLY t_a_key ON t USING btree (a)",
		"ALTER TABLE \"t\"\n  ADD CONSTRAINT \"t_a_key\" UNIQUE USING INDEX \"t_a_key\"",
	}
	if !slices.Equal(p.AfterCommit, want) {
		t.Errorf("after the commit:\n%q\nwant\n%q", p.AfterCommit, want)
	}
}

func TestInvalidIndexIsBuiltAgain(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (a integer); INSERT INTO t VALUES (1), (1)`)
	if _, err := c.ExecContext(ctx, "CREATE UNIQUE INDEX CONCURRENTLY t_a ON "+name+".t (a)"); err == nil {
		t.Fatal("the unique index was built on duplicate values")
	}
	exec(t, c, "DELETE FROM "+name+".t WHERE ctid = (SELECT min(ctid) FROM "+name+".t)")
	for _, online := range []bool{false, true} {
		var opts []postgres.Option
		if online {
			opts = append(opts, postgres.Online(time.Second))
		}
		d := postgres.New(name, opts...)
		des, err := d.Desired(ctx, c, `CREATE TABLE t (a integer); CREATE UNIQUE INDEX t_a ON t (a)`)
		if err != nil {
			t.Fatal(err)
		}
		cur, err := d.Inspect(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if !online {
			if i := cur.Table("t").Index("t_a"); i == nil || !i.Invalid {
				t.Fatalf("t_a = %+v, want an invalid index", i)
			}
			// Leave the index invalid for the online run: the plan is checked, not applied.
			p, err := d.Plan(cur, des)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(p.Changes, func(ch schemycro.Change) bool { return ch.Kind == schemycro.ChangeUniqueIndex }) {
				t.Errorf("changes %v, want the invalid index built again", p.Changes)
			}
			continue
		}
		p, err := d.Plan(cur, des)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Apply(ctx, c, p); err != nil {
			t.Fatal(err)
		}
		after, err := d.Inspect(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if diff := d.Diff(after, des); len(diff) > 0 {
			t.Errorf("did not converge: %v", diff)
		}
	}
}

func TestOnlineConstraintsAreValidatedAfterTheCommit(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE p (id integer PRIMARY KEY); CREATE TABLE t (id integer PRIMARY KEY, pid integer, a integer);
INSERT INTO p VALUES (1); INSERT INTO t VALUES (1, 1, 5), (2, 1, -1)`)
	d := postgres.New(name, postgres.Online(time.Second))
	des, err := d.Desired(ctx, c, `CREATE TABLE p (id integer PRIMARY KEY);
CREATE TABLE t (id integer PRIMARY KEY, pid integer REFERENCES p, a integer CHECK (a > 0))`)
	if err != nil {
		t.Fatal(err)
	}
	plan := func() *schemycro.Plan {
		t.Helper()
		cur, err := d.Inspect(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Plan(cur, des)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := plan()
	tx := strings.Join(p.Statements, ";\n")
	for _, s := range []string{`ADD CONSTRAINT "t_a_check" CHECK ((a > 0)) NOT VALID`, `ADD CONSTRAINT "t_pid_fkey" FOREIGN KEY (pid) REFERENCES p(id) NOT VALID`} {
		if !strings.Contains(tx, s) {
			t.Errorf("the transaction does not %s:\n%s", s, tx)
		}
	}
	want := []string{"ALTER TABLE \"t\"\n  VALIDATE CONSTRAINT \"t_a_check\"", "ALTER TABLE \"t\"\n  VALIDATE CONSTRAINT \"t_pid_fkey\""}
	if !slices.Equal(p.AfterCommit, want) {
		t.Errorf("after the commit:\n%q\nwant\n%q", p.AfterCommit, want)
	}
	if err := d.Apply(ctx, c, p); err == nil || !strings.Contains(err.Error(), "t_a_check") {
		t.Fatalf("Apply = %v, want the validation of t_a_check to fail", err)
	}
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if k := cur.Table("t").Constraint("name t_a_check"); k == nil || !strings.HasSuffix(k.Def, " NOT VALID") {
		t.Fatalf("t_a_check = %+v, want it NOT VALID", k)
	}
	exec(t, c, "UPDATE "+name+".t SET a = 1 WHERE a <= 0")
	if err := d.Apply(ctx, c, plan()); err != nil {
		t.Fatal(err)
	}
	if again := plan(); len(again.Changes) > 0 {
		t.Errorf("did not converge: %v", again.Changes)
	}
}

func TestOnlineNotNullOnANull(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer, a integer); INSERT INTO t VALUES (1, 1), (2, NULL)`)
	d := postgres.New(name, postgres.Online(time.Second))
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer, a integer NOT NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	plan := func() *schemycro.Plan {
		t.Helper()
		cur, err := d.Inspect(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		p, err := d.Plan(cur, des)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := d.Apply(ctx, c, plan()); err == nil {
		t.Fatal("Apply set NOT NULL on a column that holds a null")
	}
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if a := cur.Table("t").Column("a"); a.NotNull || len(cur.Table("t").Constraints) != 1 {
		t.Fatalf("after the failure: a NOT NULL %v, constraints %v; want a nullable and the check left", a.NotNull, cur.Table("t").Constraints)
	}
	exec(t, c, "UPDATE "+name+".t SET a = 0 WHERE a IS NULL")
	if err := d.Apply(ctx, c, plan()); err != nil {
		t.Fatal(err)
	}
	if again := plan(); len(again.Changes) > 0 {
		t.Errorf("did not converge: %v", again.Changes)
	}
}

func TestOnlinePrimaryKeyComesAfterNotNull(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, `CREATE TABLE t (id integer)`), postgres.Online(time.Second))
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer PRIMARY KEY)`)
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
	// ADD PRIMARY KEY USING INDEX would scan the table under its lock to set NOT NULL itself.
	notNull := slices.IndexFunc(p.AfterCommit, func(s string) bool { return strings.Contains(s, `ALTER COLUMN "id" SET NOT NULL`) })
	pkey := slices.IndexFunc(p.AfterCommit, func(s string) bool { return strings.Contains(s, "PRIMARY KEY USING INDEX") })
	if notNull < 0 || pkey < notNull {
		t.Errorf("after the commit, SET NOT NULL at %d and the primary key at %d:\n%s", notNull, pkey, strings.Join(p.AfterCommit, ";\n"))
	}
}

func TestBlocking(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		online         bool
		want           []string
	}{
		{"index", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", false, []string{"t"}},
		{"index online", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", true, nil},
		{"index of a new table", "", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", false, nil},
		{"drop index", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", "CREATE TABLE t (a integer)", false, nil},
		{"unique", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer UNIQUE)", false, []string{"t"}},
		{"unique online", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer UNIQUE)", true, nil},
		{"check", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer CHECK (a > 0))", false, []string{"t"}},
		{"check online", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer CHECK (a > 0))", true, nil},
		{"check NOT VALID", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer); ALTER TABLE t ADD CHECK (a > 0) NOT VALID", false, nil},
		{"foreign key", "CREATE TABLE p (id integer PRIMARY KEY); CREATE TABLE t (pid integer)",
			"CREATE TABLE p (id integer PRIMARY KEY); CREATE TABLE t (pid integer REFERENCES p)", false, []string{"p", "t"}},
		{"foreign key online", "CREATE TABLE p (id integer PRIMARY KEY); CREATE TABLE t (pid integer)",
			"CREATE TABLE p (id integer PRIMARY KEY); CREATE TABLE t (pid integer REFERENCES p)", true, nil},
		{"exclusion", "CREATE TABLE t (r int4range)", "CREATE TABLE t (r int4range, EXCLUDE USING gist (r WITH &&))", true, []string{"t"}},
		{"not null", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer NOT NULL)", false, []string{"t"}},
		{"not null online", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer NOT NULL)", true, nil},
		{"type", "CREATE TABLE t (a integer)", "CREATE TABLE t (a bigint)", true, []string{"t"}},
		{"column with a constant", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer NOT NULL DEFAULT 0)", false, nil},
		{"column with a function", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b double precision DEFAULT random())", false, []string{"t"}},
		{"stored generated column", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer GENERATED ALWAYS AS (a * 2) STORED)", false, []string{"t"}},
		{"virtual generated column", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer GENERATED ALWAYS AS (a * 2) VIRTUAL)", false, nil},
		{"identity column", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer GENERATED BY DEFAULT AS IDENTITY)", false, []string{"t"}},
		{"stored expression", "CREATE TABLE t (a integer, b integer GENERATED ALWAYS AS (a * 2) STORED)",
			"CREATE TABLE t (a integer, b integer GENERATED ALWAYS AS (a * 3) STORED)", false, []string{"t"}},
		{"unlogged", "CREATE TABLE t (a integer)", "CREATE UNLOGGED TABLE t (a integer)", true, []string{"t"}},
		{"attach partition", "CREATE TABLE p (a integer) PARTITION BY RANGE (a); CREATE TABLE t (a integer)",
			"CREATE TABLE p (a integer) PARTITION BY RANGE (a); CREATE TABLE t PARTITION OF p FOR VALUES FROM (0) TO (10)", true, []string{"t"}},
		{"new partition", "CREATE TABLE p (a integer) PARTITION BY RANGE (a)",
			"CREATE TABLE p (a integer) PARTITION BY RANGE (a); CREATE TABLE t PARTITION OF p FOR VALUES FROM (0) TO (10)", true, nil},
		{"storage parameter", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer) WITH (fillfactor = 50)", false, nil},
		{"comment", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer); COMMENT ON TABLE t IS 'x'", false, nil},
		{"domain check", "CREATE DOMAIN d AS integer; CREATE TABLE t (a d); CREATE TABLE u (a integer)",
			"CREATE DOMAIN d AS integer CHECK (VALUE > 0); CREATE TABLE t (a d); CREATE TABLE u (a integer)", true, []string{"t"}},
		{"enum label added", "CREATE TYPE e AS ENUM ('a'); CREATE TABLE t (x e)", "CREATE TYPE e AS ENUM ('a', 'b'); CREATE TABLE t (x e)", false, nil},
		{"enum created again", "CREATE TYPE e AS ENUM ('a', 'b'); CREATE TABLE t (x e)", "CREATE TYPE e AS ENUM ('a'); CREATE TABLE t (x e)", true, []string{"t"}},
		{"materialized view created again", "CREATE TABLE t (a integer); CREATE MATERIALIZED VIEW m AS SELECT a FROM t",
			"CREATE TABLE t (a integer); CREATE MATERIALIZED VIEW m AS SELECT a + 1 AS a FROM t", true, []string{"m"}},
		{"function body under an index", "CREATE FUNCTION f(integer) RETURNS integer LANGUAGE sql IMMUTABLE RETURN $1 + 1; CREATE TABLE t (a integer); CREATE INDEX t_f ON t (f(a))",
			"CREATE FUNCTION f(integer) RETURNS integer LANGUAGE sql IMMUTABLE RETURN $1 + 2; CREATE TABLE t (a integer); CREATE INDEX t_f ON t (f(a))", true, []string{"t"}},
		{"function body under an index of a materialized view",
			"CREATE FUNCTION f(integer) RETURNS integer LANGUAGE sql IMMUTABLE RETURN $1 + 1; CREATE TABLE t (a integer); CREATE MATERIALIZED VIEW m AS SELECT a FROM t; CREATE INDEX m_f ON m (f(a))",
			"CREATE FUNCTION f(integer) RETURNS integer LANGUAGE sql IMMUTABLE RETURN $1 + 2; CREATE TABLE t (a integer); CREATE MATERIALIZED VIEW m AS SELECT a FROM t; CREATE INDEX m_f ON m (f(a))", true, []string{"m"}},
		{"function body under a check", "CREATE FUNCTION f(integer) RETURNS boolean LANGUAGE sql IMMUTABLE RETURN $1 > 0; CREATE TABLE t (a integer CHECK (f(a)))",
			"CREATE FUNCTION f(integer) RETURNS boolean LANGUAGE sql IMMUTABLE RETURN $1 > -1; CREATE TABLE t (a integer CHECK (f(a)))", false, []string{"t"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			c := conn(t)
			if tc.name == "virtual generated column" {
				since(t, c, 18)
			}
			var opts []postgres.Option
			if tc.online {
				opts = append(opts, postgres.Online(time.Second))
			}
			d := postgres.New(schema(t, c, tc.from), opts...)
			des, err := d.Desired(ctx, c, tc.to)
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
			if !slices.Equal(p.Blocking, tc.want) {
				t.Errorf("Blocking = %q, want %q; plan:\n%s\nafter the commit:\n%s", p.Blocking, tc.want,
					strings.Join(p.Statements, ";\n"), strings.Join(p.AfterCommit, ";\n"))
			}
			if err := d.Apply(ctx, c, p); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAttachKeepsWhatThePartitionedTableGives(t *testing.T) {
	p := converge(t,
		`CREATE TABLE r (id integer PRIMARY KEY);
		 CREATE TABLE p (a integer CONSTRAINT p_a_fkey REFERENCES r, b integer) PARTITION BY RANGE (a);
		 CREATE INDEX p_b ON p (b);
		 CREATE TABLE t (a integer CONSTRAINT p_a_fkey REFERENCES r, b integer);
		 CREATE INDEX t_b_idx ON t (b)`,
		`CREATE TABLE r (id integer PRIMARY KEY);
		 CREATE TABLE p (a integer CONSTRAINT p_a_fkey REFERENCES r, b integer) PARTITION BY RANGE (a);
		 CREATE INDEX p_b ON p (b);
		 CREATE TABLE t PARTITION OF p FOR VALUES FROM (0) TO (10)`,
		schemycro.AttachPartition)
	// The table has the foreign key and the index that its partitioned table would give it: the
	// plan neither drops nor creates them.
	want := []string{`ALTER TABLE "p" ATTACH PARTITION "t" FOR VALUES FROM (0) TO (10)`}
	if !slices.Equal(p.Statements, want) {
		t.Errorf("plan:\n%s\nwant:\n%s", strings.Join(p.Statements, ";\n"), strings.Join(want, ";\n"))
	}
}

func TestPartitionedTableColumnsDependOnTheirTypes(t *testing.T) {
	c := conn(t)
	s, err := postgres.New(schema(t, c, `CREATE DOMAIN dm AS integer;
		CREATE TABLE t (a integer, d dm);
		CREATE TABLE p (a integer, d dm) PARTITION BY RANGE (a)`)).Inspect(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	want := s.Table("t").Column("d").DependsOn
	if got := s.Table("p").Column("d").DependsOn; len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("DependsOn of p.d = %q, want %q as t.d", got, want)
	}
}

func TestReferencesToOtherSchemas(t *testing.T) {
	ctx := t.Context()
	c := conn(t)
	other := schema(t, c, `CREATE TYPE mood AS ENUM ('a', 'b');
		CREATE FUNCTION f() RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT 1';
		CREATE TABLE r (id integer PRIMARY KEY)`)
	before, err := postgres.New(other).Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// The managed schema's table uses a type, a function and a table of the other schema. The
	// plan drops the column of the type, adds another, and changes the default.
	d := postgres.New(schema(t, c, `CREATE TABLE t (id integer PRIMARY KEY, m `+other+`.mood,
		d integer DEFAULT `+other+`.f(), rid integer REFERENCES `+other+`.r)`))
	des, err := d.Desired(ctx, c, `CREATE TABLE t (id integer PRIMARY KEY, d integer DEFAULT `+other+`.f() + 1,
		rid integer REFERENCES `+other+`.r, e `+other+`.mood)`)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	// Inspect reads the managed schema alone: the objects of the other schema appear only in
	// the definitions that name them.
	if len(cur.Tables) != 1 || len(cur.Enums) != 0 || len(cur.Functions) != 0 {
		t.Errorf("Inspect read %d tables, %d enums, %d functions; want the table t alone",
			len(cur.Tables), len(cur.Enums), len(cur.Functions))
	}
	if col := cur.Table("t").Column("m"); col == nil || col.Type != other+".mood" {
		t.Errorf("column m = %+v, want the type %s.mood", col, other)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []schemycro.ChangeKind
	for _, ch := range p.Changes {
		kinds = append(kinds, ch.Kind)
	}
	slices.Sort(kinds)
	if want := []schemycro.ChangeKind{schemycro.AddColumn, schemycro.ChangeColumnDefault, schemycro.DropColumn}; !slices.Equal(kinds, want) {
		t.Errorf("kinds %q, want %q", kinds, want)
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("apply: %v\n%s", err, strings.Join(p.Statements, ";\n"))
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if again := d.Diff(after, des); len(again) > 0 {
		t.Errorf("second diff: %v", again)
	}
	// The other schema is not changed.
	otherAfter, err := postgres.New(other).Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if left := diff.Changes(before, otherAfter); len(left) > 0 {
		t.Errorf("the other schema changed: %v", left)
	}
}

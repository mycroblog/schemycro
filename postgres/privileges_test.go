// SPDX-License-Identifier: MIT

package postgres_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/postgres"
)

// TestPrivilegesAreRead checks that a grant on each kind of object that can have privileges
// shows as a change of its privileges.
func TestPrivilegesAreRead(t *testing.T) {
	const ddl = `CREATE TABLE t (id integer PRIMARY KEY, a text);
CREATE VIEW v AS SELECT id, a FROM t;
CREATE MATERIALIZED VIEW m AS SELECT id, a FROM t;
CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql AS 'SELECT x';
CREATE DOMAIN pos AS integer;
CREATE TYPE pt AS (x integer);
CREATE TYPE span AS RANGE (SUBTYPE = integer);
CREATE SEQUENCE seq`
	grants := map[string]string{
		"table t":             "SELECT ON TABLE t",
		"column t.a":          "SELECT (a) ON TABLE t",
		"view v":              "SELECT ON TABLE v",
		"column v.a":          "SELECT (a) ON TABLE v",
		"materialized view m": "SELECT ON TABLE m",
		"column m.a":          "SELECT (a) ON TABLE m",
		"f(integer)":          "EXECUTE ON FUNCTION f(integer)",
		"domain pos()":        "USAGE ON DOMAIN pos",
		"type pt()":           "USAGE ON TYPE pt",
		"range span()":        "USAGE ON TYPE span",
		"sequence seq()":      "USAGE ON SEQUENCE seq",
	}
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	cur, err := d.Desired(ctx, c, ddl)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	granted := ddl
	for _, g := range grants {
		granted += ";\nGRANT " + g + " TO pg_monitor"
	}
	des, err := d.Desired(ctx, c, granted)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	read := map[string]bool{}
	for _, ch := range diff.Changes(cur, des) {
		if ch.Kind == schemycro.ChangePrivileges {
			read[ch.Object] = true
		}
	}
	for key := range grants {
		if !read[key] {
			t.Errorf("the grant on %s is not read", key)
		}
	}
	if len(read) != len(grants) {
		t.Errorf("read %v, want those of %v", read, grants)
	}
}

// TestPrivilegesFollowTheOwner checks that the privileges of a view and a function owned by
// another role, which the plan creates again, are those of their owner.
func TestPrivilegesFollowTheOwner(t *testing.T) {
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer, a text);
CREATE VIEW v AS SELECT id, a FROM t;
ALTER VIEW v OWNER TO pg_monitor;
CREATE FUNCTION f() RETURNS integer LANGUAGE sql AS 'SELECT 1';
ALTER FUNCTION f() OWNER TO pg_monitor`)
	d := postgres.New(name)
	applyTo(t, c, d, `CREATE TABLE t (id integer, a text);
CREATE VIEW v AS SELECT id, a AS label FROM t;
ALTER VIEW v OWNER TO pg_monitor;
REVOKE TRUNCATE ON v FROM pg_monitor;
CREATE FUNCTION f() RETURNS bigint LANGUAGE sql AS 'SELECT 1';
ALTER FUNCTION f() OWNER TO pg_monitor;
REVOKE EXECUTE ON FUNCTION f() FROM pg_monitor`)
	var acl string
	err := c.QueryRowContext(t.Context(), `
SELECT concat_ws(' | ', (SELECT relacl::text FROM pg_class WHERE relname = 'v' AND relnamespace = $1::regnamespace),
  (SELECT proacl::text FROM pg_proc WHERE proname = 'f' AND pronamespace = $1::regnamespace))`, name).Scan(&acl)
	if err != nil {
		t.Fatal(err)
	}
	const want = "{pg_monitor=arwdxtm/pg_monitor} | {=X/pg_monitor}"
	if acl != want {
		t.Errorf("privileges %s, want %s", acl, want)
	}
}

// TestPrivilegesOfOtherGrantorsAreIgnored checks that only the privileges the owner grants are
// read.
func TestPrivilegesOfOtherGrantorsAreIgnored(t *testing.T) {
	c := conn(t)
	name := schema(t, c, `CREATE TABLE t (id integer);
REVOKE ALL ON t FROM CURRENT_USER;
GRANT SELECT ON t TO pg_monitor WITH GRANT OPTION`)
	exec(t, c, "GRANT USAGE ON SCHEMA "+name+" TO pg_monitor; SET ROLE pg_monitor; GRANT SELECT ON "+name+
		".t TO pg_read_all_stats; RESET ROLE")
	s, err := postgres.New(name).Inspect(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"pg_monitor SELECT WITH GRANT OPTION"}
	if got := s.Table("t").Privileges; !slices.Equal(got, want) {
		t.Errorf("privileges %q, want %q", got, want)
	}
}

// TestPrivilegesIgnoreTheOwner checks that the default privileges of objects whose owners differ
// are the same.
func TestPrivilegesIgnoreTheOwner(t *testing.T) {
	const ddl = `CREATE TABLE t (id integer);
CREATE FUNCTION f() RETURNS integer LANGUAGE sql AS 'SELECT 1'`
	ctx := t.Context()
	c := conn(t)
	d := postgres.New(schema(t, c, ""))
	cur, err := d.Desired(ctx, c, ddl+`;
ALTER TABLE t OWNER TO pg_monitor;
ALTER FUNCTION f() OWNER TO pg_monitor`)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	des, err := d.Desired(ctx, c, ddl)
	if err != nil {
		t.Fatalf("Desired: %v", err)
	}
	if got := cur.Table("t").Owner; got != "pg_monitor" {
		t.Errorf("owner %q, want pg_monitor", got)
	}
	if changes := d.Diff(cur, des); len(changes) > 0 {
		t.Errorf("changes %v, want none", changes)
	}
}

// TestColumnAddedAgainGetsItsPrivileges checks that a column the plan drops and adds again, in a
// table owned by another role, gets its privileges, those its owner grants itself included.
func TestColumnAddedAgainGetsItsPrivileges(t *testing.T) {
	c := conn(t)
	since(t, c, 18)
	d := postgres.New(schema(t, c, `CREATE TABLE t (id integer, a integer GENERATED ALWAYS AS (id + 1) STORED);
ALTER TABLE t OWNER TO pg_monitor;
GRANT SELECT (a) ON t TO pg_read_all_stats`))
	// Making a stored generated column virtual drops it and adds it again.
	p := applyTo(t, c, d, `CREATE TABLE t (id integer, a integer GENERATED ALWAYS AS (id + 1) VIRTUAL);
ALTER TABLE t OWNER TO pg_monitor;
GRANT SELECT (a) ON t TO pg_monitor, pg_read_all_stats`)
	if !strings.Contains(strings.Join(p.Statements, ";\n"), `DROP COLUMN "a"`) {
		t.Errorf("the plan does not drop the column")
	}
}

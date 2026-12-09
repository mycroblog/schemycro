// SPDX-License-Identifier: MIT

package sqlite_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/sqlite"
)

// open returns the connection of a new in-memory database with foreign keys enforced, holding
// ddl.
func open(t *testing.T, ddl string) *sql.Conn {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	c, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if ddl != "" {
		exec(t, c, ddl)
	}
	return c
}

func exec(t *testing.T, c *sql.Conn, query string) {
	t.Helper()
	if _, err := c.ExecContext(t.Context(), query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func plan(t *testing.T, c *sql.Conn, to string) *schemycro.Plan {
	t.Helper()
	d := sqlite.New()
	des, err := d.Desired(t.Context(), open(t, ""), to)
	if err != nil {
		t.Fatalf("desired: %v", err)
	}
	cur, err := d.Inspect(t.Context(), c)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	p, err := d.Plan(cur, des)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	t.Logf("plan:\n%s", strings.Join(p.Statements, ";\n"))
	return p
}

// converge applies the plan from from to to on c, which holds from, and checks the result.
func converge(t *testing.T, c *sql.Conn, to string, kinds ...schemycro.ChangeKind) *schemycro.Plan {
	t.Helper()
	ctx := t.Context()
	d := sqlite.New()
	p := plan(t, c, to)
	for _, k := range kinds {
		if !slices.ContainsFunc(p.Changes, func(c schemycro.Change) bool { return c.Kind == k }) {
			t.Errorf("no change of kind %q in %v", k, p.Changes)
		}
	}
	if err := d.Apply(ctx, c, p); err != nil {
		t.Fatalf("apply: %v", err)
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatalf("inspect after: %v", err)
	}
	des, err := d.Desired(ctx, open(t, ""), to)
	if err != nil {
		t.Fatal(err)
	}
	if again := d.Diff(after, des); len(again) > 0 {
		t.Errorf("second diff: %v", again)
	}
	var fk bool
	if err := c.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || !fk {
		t.Errorf("foreign_keys = %v (%v) after Apply, want on", fk, err)
	}
	return p
}

func TestAddColumnKeepsTheText(t *testing.T) {
	c := open(t, `CREATE TABLE a (id TEXT PRIMARY KEY)`)
	p := converge(t, c, `CREATE TABLE a (id TEXT PRIMARY KEY, added TEXT CHECK (added IN ('A', 'b')), n INTEGER NOT NULL DEFAULT 0)`, schemycro.AddColumn)
	want := []string{
		`ALTER TABLE "a" ADD COLUMN added TEXT CHECK (added IN ('A', 'b'))`,
		`ALTER TABLE "a" ADD COLUMN n INTEGER NOT NULL DEFAULT 0`,
	}
	if !slices.Equal(p.Statements, want) {
		t.Errorf("statements = %q, want %q", p.Statements, want)
	}
}

func TestIndexes(t *testing.T) {
	c := open(t, `
		CREATE TABLE t (a TEXT, b TEXT, c TEXT, d TEXT);
		CREATE INDEX t_gone ON t (a);
		CREATE INDEX t_changed ON t (a, b);
		CREATE INDEX t_unique ON t (c);
		CREATE INDEX t_partial ON t (d) WHERE d IS NOT NULL`)
	p := converge(t, c, `
		CREATE TABLE t (a TEXT, b TEXT, c TEXT, d TEXT);
		CREATE INDEX t_changed ON t (b, a);
		CREATE UNIQUE INDEX t_unique ON t (c);
		CREATE INDEX t_partial ON t (d) WHERE d <> '';
		CREATE INDEX t_added ON t (b);
		CREATE UNIQUE INDEX t_added_unique ON t (lower(d))`,
		schemycro.AddIndex, schemycro.AddUniqueIndex, schemycro.DropIndex,
		schemycro.ChangeIndex, schemycro.ChangeUniqueIndex)
	for _, s := range p.Statements {
		if strings.Contains(s, "TABLE") {
			t.Errorf("an index change rebuilt the table: %s", s)
		}
	}
}

func TestRebuildKeepsRowsIndexesAndOptions(t *testing.T) {
	ctx := t.Context()
	c := open(t, `
		CREATE TABLE p (id TEXT PRIMARY KEY, name TEXT NOT NULL) STRICT, WITHOUT ROWID;
		CREATE INDEX p_name ON p (name);
		CREATE UNIQUE INDEX p_lower_name ON p (lower(name)) WHERE name <> '';
		CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT NOT NULL REFERENCES p (id)) STRICT;
		INSERT INTO p VALUES ('1', 'one'), ('2', 'two');
		INSERT INTO c VALUES ('a', '1'), ('b', '2')`)
	p := converge(t, c, `
		CREATE TABLE p (
		  id TEXT PRIMARY KEY,
		  name TEXT NOT NULL CHECK (name <> ''),
		  note TEXT NOT NULL DEFAULT ''
		) STRICT, WITHOUT ROWID;
		CREATE INDEX p_name ON p (name);
		CREATE UNIQUE INDEX p_lower_name ON p (lower(name)) WHERE name <> '';
		CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT NOT NULL REFERENCES p (id)) STRICT`,
		schemycro.AddCheck)
	if !slices.ContainsFunc(p.Statements, func(s string) bool { return strings.HasPrefix(s, `DROP TABLE "p"`) }) {
		t.Fatalf("the table was not rebuilt")
	}
	var got []string
	rows, err := c.QueryContext(ctx, "SELECT p.id || p.name || p.note || c.id FROM c JOIN p ON p.id = c.p_id ORDER BY c.id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"1onea", "2twob"}; !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
	var sqlText string
	if err := c.QueryRowContext(ctx, "SELECT sql FROM sqlite_schema WHERE name = 'p'").Scan(&sqlText); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(sqlText, ") STRICT, WITHOUT ROWID") {
		t.Errorf("table options lost: %s", sqlText)
	}
	if _, err := c.ExecContext(ctx, "INSERT INTO c VALUES ('x', 'missing')"); err == nil {
		t.Error("the foreign key of c is not enforced after the rebuild")
	}
}

func TestForeignKeyViolations(t *testing.T) {
	ctx := t.Context()
	d := sqlite.New()
	c := open(t, `
		CREATE TABLE p (id TEXT PRIMARY KEY);
		CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT);
		INSERT INTO c VALUES ('a', 'missing')`)
	p := plan(t, c, `CREATE TABLE p (id TEXT PRIMARY KEY); CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT REFERENCES p (id))`)
	before, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(ctx, c, p); err == nil {
		t.Fatal("Apply committed a plan that adds a foreign-key violation")
	}
	after, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d.Diff(before, after); len(diff) > 0 {
		t.Errorf("a rolled-back apply changed the schema: %v", diff)
	}

	// A violation present before the plan does not block it.
	c = open(t, `
		CREATE TABLE p (id TEXT PRIMARY KEY);
		CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT REFERENCES p (id));
		PRAGMA foreign_keys = OFF;
		INSERT INTO c VALUES ('a', 'missing');
		PRAGMA foreign_keys = ON`)
	converge(t, c, `CREATE TABLE p (id TEXT PRIMARY KEY); CREATE TABLE c (id TEXT PRIMARY KEY, p_id TEXT REFERENCES p (id), note TEXT NOT NULL DEFAULT '' CHECK (note = note))`)
}

func TestDesiredNeedsAnEmptyDatabase(t *testing.T) {
	if _, err := sqlite.New().Desired(t.Context(), open(t, "CREATE TABLE t (id TEXT)"), "CREATE TABLE u (id TEXT)"); err == nil {
		t.Error("Desired accepted a database that holds a table")
	}
}

func TestDesiredCompilesDefaults(t *testing.T) {
	for _, ddl := range []string{
		`CREATE TABLE t (a TEXT DEFAULT 'x', b INT DEFAULT -1, c REAL DEFAULT +1.5, d BLOB DEFAULT X'00',
			e TEXT DEFAULT NULL, f INT DEFAULT TRUE, g TEXT DEFAULT CURRENT_TIMESTAMP, h TEXT DEFAULT CURRENT_DATE,
			i TEXT DEFAULT (datetime('now')), j TEXT DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now')), k INT DEFAULT (1 + 2),
			"l m" TEXT DEFAULT 'it''s')`,
	} {
		if _, err := sqlite.New().Desired(t.Context(), open(t, ""), ddl); err != nil {
			t.Errorf("Desired refused a default that SQLite evaluates: %v", err)
		}
	}
	dev := open(t, "")
	_, err := sqlite.New().Desired(t.Context(), dev, "CREATE TABLE events (id TEXT NOT NULL, at TEXT DEFAULT (now(6)))")
	if err == nil || !strings.Contains(err.Error(), "events") || !strings.Contains(err.Error(), "now") {
		t.Errorf("Desired: %v, want an error naming events and the unknown function", err)
	}
	var n int
	if err := dev.QueryRowContext(t.Context(), "SELECT count(*) FROM events").Scan(&n); err != nil || n != 0 {
		t.Errorf("events holds %d rows (%v), want none", n, err)
	}
}

func TestDesiredCompilesViews(t *testing.T) {
	if _, err := sqlite.New().Desired(t.Context(), open(t, ""), `CREATE TABLE t (id TEXT);
CREATE VIEW b AS SELECT id FROM t; CREATE VIEW a AS SELECT id FROM b`); err != nil {
		t.Errorf("Desired refused views that read what exists: %v", err)
	}
	_, err := sqlite.New().Desired(t.Context(), open(t, ""), "CREATE VIEW orphan AS SELECT x FROM missing")
	if err == nil || !strings.Contains(err.Error(), "orphan") || !strings.Contains(err.Error(), "missing") {
		t.Errorf("Desired: %v, want an error naming orphan and the missing table", err)
	}
}

func TestDesiredCompilesTriggers(t *testing.T) {
	if _, err := sqlite.New().Desired(t.Context(), open(t, ""), `CREATE TABLE t (id TEXT, g TEXT AS (id || '!'));
CREATE TABLE log (id TEXT, what TEXT);
CREATE VIEW v AS SELECT id FROM t;
CREATE TRIGGER t_ins AFTER INSERT ON t BEGIN INSERT INTO log VALUES (new.id, 'insert'); END;
CREATE TRIGGER t_upd AFTER UPDATE OF id ON t BEGIN INSERT INTO log VALUES (new.id, 'update'); END;
CREATE TRIGGER t_del AFTER DELETE ON t BEGIN INSERT INTO log VALUES (old.id, 'delete'); END;
CREATE TRIGGER v_ins INSTEAD OF INSERT ON v BEGIN INSERT INTO t (id) VALUES (new.id); END;
CREATE TRIGGER v_upd INSTEAD OF UPDATE ON v BEGIN UPDATE t SET id = new.id WHERE id = old.id; END;
CREATE TRIGGER v_del INSTEAD OF DELETE ON v BEGIN DELETE FROM t WHERE id = old.id; END`); err != nil {
		t.Errorf("Desired refused triggers that use what exists: %v", err)
	}
	for _, tc := range []struct{ name, ddl string }{
		{"on_insert", "CREATE TRIGGER on_insert AFTER INSERT ON t BEGIN INSERT INTO missing VALUES (1); END"},
		{"on_update", "CREATE TRIGGER on_update BEFORE UPDATE OF id ON t BEGIN INSERT INTO missing VALUES (1); END"},
		{"on_delete", "CREATE TRIGGER on_delete AFTER DELETE ON t BEGIN INSERT INTO missing VALUES (1); END"},
		{"on_view", "CREATE VIEW v AS SELECT id FROM t; CREATE TRIGGER on_view INSTEAD OF UPDATE ON v BEGIN INSERT INTO missing VALUES (1); END"},
	} {
		_, err := sqlite.New().Desired(t.Context(), open(t, ""), "CREATE TABLE t (id TEXT); "+tc.ddl)
		if err == nil || !strings.Contains(err.Error(), tc.name) || !strings.Contains(err.Error(), "missing") {
			t.Errorf("Desired: %v, want an error naming %s and the missing table", err, tc.name)
		}
	}
}

func TestUnsupported(t *testing.T) {
	for _, tc := range []struct{ kind, name, ddl string }{
		{"rtree virtual table", "v", "CREATE VIRTUAL TABLE v USING rtree(id, minx, maxx)"},
		{"fts5vocab virtual table", "v", "CREATE VIRTUAL TABLE f USING fts5(a); CREATE VIRTUAL TABLE v USING fts5vocab(f, 'row')"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var u *schemycro.UnsupportedError
			_, err := sqlite.New().Desired(t.Context(), open(t, ""), tc.ddl)
			if !errors.As(err, &u) || u.Kind != tc.kind || u.Name != tc.name {
				t.Errorf("Desired: %v, want %s %s unsupported", err, tc.kind, tc.name)
			}
			_, err = sqlite.New().Inspect(t.Context(), open(t, tc.ddl))
			if !errors.As(err, &u) || u.Kind != tc.kind || u.Name != tc.name {
				t.Errorf("Inspect: %v, want %s %s unsupported", err, tc.kind, tc.name)
			}
		})
	}
}

func TestSQLText(t *testing.T) {
	// Blob literals, quoted identifiers, and comments in the statement: the parse must agree
	// with SQLite's pragmas, and the text must normalize to the same model however it is
	// written.
	c := open(t, `
		CREATE TABLE "Odd ""Name""" (
		  -- a comment with a comma, and a parenthesis (
		  [id] TEXT PRIMARY KEY, /* a block comment, ( */
		  "b,lob" BLOB DEFAULT X'00ff' CHECK ("b,lob" <> x''),
		  `+"`c`"+` TEXT NOT NULL DEFAULT 'it''s, (fine)' COLLATE nocase,
		  d INTEGER REFERENCES "Odd ""Name""" ([id]) NOT DEFERRABLE INITIALLY IMMEDIATE
		) STRICT`)
	s, err := sqlite.New().Inspect(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	tbl := s.Table(`Odd "Name"`)
	if tbl == nil || len(tbl.Columns) != 4 || tbl.Options != "strict" {
		t.Fatalf("parsed %+v", tbl)
	}
	if col := tbl.Column("b,lob"); col == nil || col.Default != "X'00ff'" {
		t.Errorf("column b,lob: %+v", col)
	}
	if col := tbl.Column("c"); col == nil || col.Default != "'it''s, (fine)'" || col.Collation != "nocase" || !col.NotNull {
		t.Errorf("column c: %+v", col)
	}
	same := open(t, `
		create table "Odd ""Name""" (
		  ID text primary key,
		  "b,lob" blob default x'00ff' check ("b,lob"<>x''),
		  "c" text not null default 'it''s, (fine)' collate NOCASE,
		  d integer references "Odd ""Name"""(id) not deferrable initially immediate
		) strict`)
	s2, err := sqlite.New().Inspect(t.Context(), same)
	if err != nil {
		t.Fatal(err)
	}
	if left := diff.Changes(s, s2); len(left) > 0 {
		t.Errorf("the same table written differently differs: %v", left)
	}
}

func TestApplyRefusesStatementsAfterTheCommit(t *testing.T) {
	c := open(t, "CREATE TABLE t (id integer PRIMARY KEY)")
	p := &schemycro.Plan{Statements: []string{"CREATE TABLE u (id integer)"}, AfterCommit: []string{"CREATE TABLE v (id integer)"}}
	if err := sqlite.New().Apply(t.Context(), c, p); err == nil {
		t.Fatal("Apply ran a plan with statements after the commit")
	}
	var n int
	if err := c.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_schema WHERE name IN ('u', 'v')").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d tables of the refused plan exist", n)
	}
}

func TestBlocking(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		want           []string
	}{
		{"rebuild", "CREATE TABLE t (a integer)", "CREATE TABLE t (a text)", []string{"t"}},
		{"index", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", []string{"t"}},
		{"changed index", "CREATE TABLE t (a integer, b integer); CREATE INDEX t_a ON t (a)",
			"CREATE TABLE t (a integer, b integer); CREATE INDEX t_a ON t (a, b)", []string{"t"}},
		{"drop index", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", "CREATE TABLE t (a integer)", nil},
		{"column", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer)", nil},
		{"column with a check", "CREATE TABLE t (a integer)", "CREATE TABLE t (a integer, b integer CHECK (b > 0))", []string{"t"}},
		{"new table", "", "CREATE TABLE t (a integer); CREATE INDEX t_a ON t (a)", nil},
		{"FTS5 table with an external content table", "CREATE TABLE t (a text)",
			"CREATE TABLE t (a text); CREATE VIRTUAL TABLE f USING fts5(a, content=t)", []string{"t"}},
		{"FTS5 table with an external content table named by a string", "CREATE TABLE t (a text)",
			"CREATE TABLE t (a text); CREATE VIRTUAL TABLE f USING fts5(a, content='t')", []string{"t"}},
		{"FTS5 table", "", "CREATE VIRTUAL TABLE f USING fts5(a)", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := open(t, tc.from)
			p := plan(t, c, tc.to)
			if !slices.Equal(p.Blocking, tc.want) {
				t.Errorf("Blocking = %q, want %q", p.Blocking, tc.want)
			}
			if err := sqlite.New().Apply(t.Context(), c, p); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInspectVirtualTable(t *testing.T) {
	c := open(t, `CREATE TABLE doc (id INTEGER PRIMARY KEY, body TEXT);
		CREATE VIRTUAL TABLE "Doc FTS" USING FTS5(Body, content = 'doc', content_rowid=id, tokenize = "porter unicode61")`)
	s, err := sqlite.New().Inspect(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	// The shadow tables of the virtual tables are not tables.
	if len(s.Tables) != 1 || s.Tables[0].Name != "doc" {
		t.Errorf("tables %v, want doc alone", s.Tables)
	}
	v := s.VirtualTable("Doc FTS")
	if v == nil {
		t.Fatalf("no virtual table Doc FTS in %v", s.VirtualTables)
	}
	want := []string{"body", "content = 'doc'", "content_rowid = id", `tokenize = "porter unicode61"`}
	if v.Module != "fts5" || !slices.Equal(v.Arguments, want) {
		t.Errorf("module %q, arguments %q; want fts5, %q", v.Module, v.Arguments, want)
	}
}

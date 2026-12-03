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

func TestTables(t *testing.T) {
	c := open(t, `CREATE TABLE gone (id TEXT PRIMARY KEY); CREATE TABLE kept (id TEXT PRIMARY KEY); CREATE TABLE opts (id TEXT PRIMARY KEY)`)
	converge(t, c, `
		CREATE TABLE kept (id TEXT PRIMARY KEY);
		CREATE TABLE opts (id TEXT PRIMARY KEY) STRICT, WITHOUT ROWID;
		CREATE TABLE added (id TEXT PRIMARY KEY, kept_id TEXT NOT NULL REFERENCES kept (id)) STRICT;
		CREATE INDEX added_kept_id ON added (kept_id)`,
		schemycro.AddTable, schemycro.DropTable, schemycro.ChangeTableOptions)
}

func TestColumns(t *testing.T) {
	c := open(t, `
		CREATE TABLE t (
		  id TEXT PRIMARY KEY,
		  gone TEXT,
		  code TEXT,
		  nullable TEXT,
		  required TEXT NOT NULL,
		  d INTEGER DEFAULT 1,
		  name TEXT,
		  g INTEGER AS (d + 1),
		  conflict TEXT NOT NULL
		);
		CREATE TABLE a (id TEXT PRIMARY KEY);
		CREATE TABLE r (id TEXT PRIMARY KEY)`)
	converge(t, c, `
		CREATE TABLE t (
		  id TEXT PRIMARY KEY,
		  code INTEGER,
		  nullable TEXT NOT NULL,
		  required TEXT,
		  d INTEGER DEFAULT 2,
		  name TEXT COLLATE NOCASE,
		  g INTEGER GENERATED ALWAYS AS (d + 2) STORED,
		  conflict TEXT NOT NULL ON CONFLICT REPLACE
		);
		CREATE TABLE a (
		  id TEXT PRIMARY KEY,
		  added TEXT,
		  "Quoted" TEXT DEFAULT 'x' CHECK ("Quoted" <> ''),
		  v INTEGER AS (length(id)) VIRTUAL,
		  r_id TEXT REFERENCES r (id)
		);
		CREATE TABLE r (id TEXT PRIMARY KEY, required TEXT NOT NULL)`,
		schemycro.AddColumn, schemycro.AddNotNullColumn, schemycro.DropColumn,
		schemycro.ChangeColumnType, schemycro.SetColumnNotNull, schemycro.DropColumnNotNull,
		schemycro.ChangeColumnDefault, schemycro.ChangeColumnCollation, schemycro.ChangeColumnGenerated,
		schemycro.ChangeColumn)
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

func TestConstraints(t *testing.T) {
	c := open(t, `
		CREATE TABLE p (id TEXT PRIMARY KEY, code TEXT UNIQUE, other TEXT);
		CREATE TABLE q (
		  id TEXT, a TEXT UNIQUE, b TEXT, c TEXT,
		  n INTEGER CONSTRAINT q_n CHECK (n > 0), m INTEGER CHECK (m > 0),
		  p_id TEXT CONSTRAINT q_p_id REFERENCES p (id), p_code TEXT REFERENCES p (code),
		  CONSTRAINT q_pkey PRIMARY KEY (id), CONSTRAINT q_bc UNIQUE (b, c)
		);
		CREATE TABLE r (id TEXT PRIMARY KEY, x TEXT);
		CREATE TABLE s (id TEXT)`)
	converge(t, c, `
		CREATE TABLE p (id TEXT PRIMARY KEY, code TEXT UNIQUE, other TEXT UNIQUE);
		CREATE TABLE q (
		  id TEXT NOT NULL, a TEXT, b TEXT, c TEXT,
		  n INTEGER CONSTRAINT q_n CHECK (n > 1), m INTEGER, o INTEGER CHECK (o > 0),
		  p_id TEXT CONSTRAINT q_p_id REFERENCES p (id) ON DELETE CASCADE, p_code TEXT, p_other TEXT REFERENCES p (other),
		  CONSTRAINT q_pkey PRIMARY KEY (id, a), CONSTRAINT q_bc UNIQUE (c, b)
		);
		CREATE TABLE r (id TEXT, x TEXT);
		CREATE TABLE s (id TEXT PRIMARY KEY)`,
		schemycro.AddPrimaryKey, schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey,
		schemycro.AddUnique, schemycro.DropUnique, schemycro.ChangeUnique,
		schemycro.AddCheck, schemycro.DropCheck, schemycro.ChangeCheck,
		schemycro.AddForeignKey, schemycro.DropForeignKey, schemycro.ChangeForeignKey)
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

func TestUnsupported(t *testing.T) {
	for _, tc := range []struct{ kind, name, ddl string }{
		{"view", "v", "CREATE TABLE t (id TEXT); CREATE VIEW v AS SELECT id FROM t"},
		{"trigger", "tg", "CREATE TABLE t (id TEXT); CREATE TRIGGER tg AFTER INSERT ON t BEGIN SELECT 1; END"},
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
	if diff := schemycro.Diff(s, s2); len(diff) > 0 {
		t.Errorf("the same table written differently differs: %v", diff)
	}
}

// SPDX-License-Identifier: MIT

package sqlite_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/mycroblog/schemycro/sqlite"
)

// The checks on databases that hold rows (ADR-0023 §2 of mycroblog/my).

// rowsOf returns the rows of query, each as its columns joined by "|".
func rowsOf(t *testing.T, c *sql.Conn, query string) []string {
	t.Helper()
	rows, err := c.QueryContext(t.Context(), query)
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

func wantRows(t *testing.T, c *sql.Conn, query string, want ...string) {
	t.Helper()
	if got := rowsOf(t, c, query); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", query, got, want)
	}
}

func TestRowsRebuildWithForeignKeysInAndOut(t *testing.T) {
	ctx := t.Context()
	c := open(t, `
		CREATE TABLE accounts (id TEXT PRIMARY KEY, name TEXT NOT NULL) STRICT;
		CREATE TABLE statuses (
		  id TEXT PRIMARY KEY,
		  account_id TEXT NOT NULL REFERENCES accounts (id),
		  reply_to TEXT REFERENCES statuses (id),
		  body TEXT NOT NULL
		) STRICT;
		CREATE INDEX statuses_account_id ON statuses (account_id);
		CREATE UNIQUE INDEX statuses_body ON statuses (body) WHERE body <> '';
		CREATE TABLE favourites (
		  status_id TEXT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
		  account_id TEXT NOT NULL REFERENCES accounts (id),
		  PRIMARY KEY (status_id, account_id)
		) STRICT, WITHOUT ROWID;
		INSERT INTO accounts VALUES ('a1', 'alice'), ('a2', 'bob');
		INSERT INTO statuses VALUES ('s1', 'a1', NULL, 'hello'), ('s2', 'a2', 's1', 'hi'), ('s3', 'a1', 's2', '');
		INSERT INTO favourites VALUES ('s1', 'a2'), ('s2', 'a1'), ('s3', 'a2')`)
	// statuses is rebuilt: a column changes type and gains a CHECK, a column goes, and one is
	// added that ADD COLUMN cannot add. favourites references it, and it references accounts
	// and itself.
	p := converge(t, c, `
		CREATE TABLE accounts (id TEXT PRIMARY KEY, name TEXT NOT NULL) STRICT;
		CREATE TABLE statuses (
		  id TEXT PRIMARY KEY,
		  account_id TEXT NOT NULL REFERENCES accounts (id),
		  reply_to TEXT REFERENCES statuses (id),
		  body TEXT NOT NULL CHECK (length(body) < 100),
		  created_at INTEGER NOT NULL DEFAULT (unixepoch())
		) STRICT;
		CREATE INDEX statuses_account_id ON statuses (account_id);
		CREATE UNIQUE INDEX statuses_body ON statuses (body) WHERE body <> '';
		CREATE TABLE favourites (
		  status_id TEXT NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
		  account_id TEXT NOT NULL REFERENCES accounts (id),
		  PRIMARY KEY (status_id, account_id)
		) STRICT, WITHOUT ROWID`)
	if !slices.Contains(p.Statements, `DROP TABLE "statuses"`) {
		t.Fatalf("statuses was not rebuilt")
	}
	wantRows(t, c, "SELECT id, account_id, reply_to, body, created_at > 0 FROM statuses ORDER BY id",
		"s1|a1|NULL|hello|1", "s2|a2|s1|hi|1", "s3|a1|s2||1")
	wantRows(t, c, "SELECT f.status_id, f.account_id, s.body FROM favourites f JOIN statuses s ON s.id = f.status_id ORDER BY 1",
		"s1|a2|hello", "s2|a1|hi", "s3|a2|")
	wantRows(t, c, "PRAGMA foreign_key_check")
	wantRows(t, c, "SELECT name FROM sqlite_schema WHERE type = 'index' AND tbl_name = 'statuses' AND sql IS NOT NULL ORDER BY name",
		"statuses_account_id", "statuses_body")
	// The references still hold after the rebuild: the cascade from statuses to favourites
	// works, and a reference to a missing row is refused.
	exec(t, c, "DELETE FROM statuses WHERE id = 's3'")
	wantRows(t, c, "SELECT status_id FROM favourites ORDER BY 1", "s1", "s2")
	if _, err := c.ExecContext(ctx, "INSERT INTO statuses (id, account_id, body) VALUES ('s9', 'missing', 'x')"); err == nil {
		t.Error("the foreign key from statuses to accounts is not enforced after the rebuild")
	}
	if _, err := c.ExecContext(ctx, "INSERT INTO statuses (id, account_id, body) VALUES ('s9', 'a1', 'hello')"); err == nil {
		t.Error("the unique index on statuses is not enforced after the rebuild")
	}
}

func TestRowsAddNotNullColumnWithDefault(t *testing.T) {
	c := open(t, `
		CREATE TABLE t (id TEXT PRIMARY KEY) STRICT;
		CREATE TABLE u (id TEXT PRIMARY KEY) STRICT;
		INSERT INTO t VALUES ('a'), ('b');
		INSERT INTO u VALUES ('a')`)
	converge(t, c, `
		CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER NOT NULL DEFAULT 7) STRICT;
		CREATE TABLE u (id TEXT PRIMARY KEY, at INTEGER NOT NULL DEFAULT (42)) STRICT`)
	wantRows(t, c, "SELECT id, n FROM t ORDER BY id", "a|7", "b|7")
	wantRows(t, c, "SELECT id, at FROM u", "a|42")
}

func TestRowsViolatingChangesRollBack(t *testing.T) {
	const from = `
		CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER, code TEXT) STRICT;
		CREATE TABLE kept (id TEXT PRIMARY KEY) STRICT;
		INSERT INTO t VALUES ('a', -1, 'x'), ('b', NULL, 'x');
		INSERT INTO kept VALUES ('k')`
	for _, tc := range []struct{ name, to string }{
		{"check", `CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER CHECK (n IS NULL OR n > 0), code TEXT) STRICT`},
		{"unique index", `CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER, code TEXT) STRICT; CREATE UNIQUE INDEX t_code ON t (code)`},
		{"not null", `CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER NOT NULL, code TEXT) STRICT`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			d := sqlite.New()
			c := open(t, from)
			// The plan also adds a table and an index, and drops a table: none of it may stay.
			p := plan(t, c, tc.to+`; CREATE TABLE added (id TEXT PRIMARY KEY); CREATE INDEX added_id ON added (id)`)
			before, err := d.Inspect(ctx, c)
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
			wantRows(t, c, "SELECT id, n, code FROM t ORDER BY id", "a|-1|x", "b|NULL|x")
			wantRows(t, c, "SELECT id FROM kept", "k")
		})
	}
}

func TestRowsFTS5StaysInStepWithItsContent(t *testing.T) {
	dir := os.DirFS("../internal/cases/testdata/virtual-tables")
	read := func(name string) string {
		b, err := fs.ReadFile(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	c := open(t, read("sqlite.from.sql")+read("sqlite.rows.sql"))
	converge(t, c, read("sqlite.to.sql"))
	// integrity-check fails on an index that does not hold what its content table does.
	check := func() {
		t.Helper()
		for _, v := range []string{"doc_fts", "note_fts", "tag_fts", "keep"} {
			exec(t, c, "INSERT INTO "+v+"("+v+", rank) VALUES ('integrity-check', 1)")
		}
	}
	check()
	// doc_fts is filled again, with its new tokenizer.
	wantRows(t, c, "SELECT rowid FROM doc_fts WHERE doc_fts MATCH 'bodies' ORDER BY rowid", "1", "2")
	// note keeps the rowids note_fts indexes it by.
	wantRows(t, c, "SELECT rowid, text FROM note ORDER BY rowid", "3|one", "9|three")
	wantRows(t, c, "SELECT rowid FROM note_fts WHERE note_fts MATCH 'three'", "9")
	wantRows(t, c, "SELECT rowid FROM tag_fts WHERE tag_fts MATCH 'red'", "1")
	wantRows(t, c, "SELECT a, b FROM keep WHERE keep MATCH 'kept'", "kept|as is")
	// The triggers keep the indexes in step.
	exec(t, c, "UPDATE doc SET title = 'gamma' WHERE id = 1")
	exec(t, c, "DELETE FROM note WHERE rowid = 9")
	exec(t, c, "INSERT INTO tag VALUES ('green')")
	check()
	wantRows(t, c, "SELECT rowid FROM doc_fts WHERE doc_fts MATCH 'gamma'", "1")
	wantRows(t, c, "SELECT rowid FROM doc_fts WHERE doc_fts MATCH 'alpha'")
	wantRows(t, c, "SELECT rowid FROM note_fts WHERE note_fts MATCH 'three'")
	wantRows(t, c, "SELECT rowid FROM tag_fts WHERE tag_fts MATCH 'green'", "3")
}

func TestRowsRebuildKeepsRowids(t *testing.T) {
	c := open(t, `
		CREATE TABLE plain (a TEXT);
		CREATE TABLE named ("rowid" TEXT, a TEXT);
		CREATE TABLE all3 ("rowid" TEXT, "_rowid_" TEXT, "oid" TEXT, a TEXT);
		CREATE TABLE norowid (k TEXT PRIMARY KEY, a TEXT) WITHOUT ROWID;
		INSERT INTO plain (rowid, a) VALUES (3, 'x'), (7, 'y');
		INSERT INTO named (_rowid_, "rowid", a) VALUES (4, 'r', 'x'), (8, 's', 'y');
		INSERT INTO all3 VALUES ('r', 'u', 'o', 'x');
		INSERT INTO norowid VALUES ('k', 'x')`)
	// Each table is rebuilt for a new check. A rowid table keeps its rowids, by the first of
	// rowid, _rowid_ and oid that no column takes.
	converge(t, c, `
		CREATE TABLE plain (a TEXT CHECK (a <> ''));
		CREATE TABLE named ("rowid" TEXT, a TEXT CHECK (a <> ''));
		CREATE TABLE all3 ("rowid" TEXT, "_rowid_" TEXT, "oid" TEXT, a TEXT CHECK (a <> ''));
		CREATE TABLE norowid (k TEXT PRIMARY KEY, a TEXT CHECK (a <> '')) WITHOUT ROWID`)
	wantRows(t, c, "SELECT rowid, a FROM plain ORDER BY a", "3|x", "7|y")
	wantRows(t, c, `SELECT _rowid_, "rowid", a FROM named ORDER BY a`, "4|r|x", "8|s|y")
	wantRows(t, c, `SELECT "rowid", "_rowid_", "oid", a FROM all3`, "r|u|o|x")
	wantRows(t, c, "SELECT k, a FROM norowid", "k|x")
}

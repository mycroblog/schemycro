// SPDX-License-Identifier: MIT

package postgres

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// quoteSeeds are names that try to leave the quotes of an identifier.
var quoteSeeds = []string{
	`plain`, `a"b`, `"`, `""`, `"; DROP TABLE victim; --`, `x"); DROP TABLE victim; --`, `a" (y int); DROP TABLE victim; --`,
	`a'b`, "a`b", `[a]`, `a b`, "a\nb", "a\rb", "a\tb", `--`, `/*`, `*/`, `a;b`, `\`, `\"`,
	`victim`, `SELECT`, `日本語`, "\u200b", "a\x00b", "\x00", "x\"\x00; DROP TABLE victim", "\xff\xfe",
	strings.Repeat("a", 64), strings.Repeat("é", 40), `U&"x"`, `$1`, `?`, `:a`, `@a`,
}

// FuzzQuoteIdent checks that a name quoted by quoteIdent cannot leave its quotes: creating a
// table so named beside the table victim, in a schema of its own, either fails and changes
// nothing, or creates one table whose name is the name cut to PostgreSQL's 63 bytes, and victim
// remains. It runs when SCHEMYCRO_PG_URL is set.
func FuzzQuoteIdent(f *testing.F) {
	for _, s := range quoteSeeds {
		f.Add(s)
	}
	url := os.Getenv("SCHEMYCRO_PG_URL")
	if url == "" {
		f.Skip("SCHEMYCRO_PG_URL is not set")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = db.Close() })
	f.Fuzz(func(t *testing.T, name string) {
		ctx := t.Context()
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		schema := "quote_" + hex.EncodeToString(b)
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.ExecContext(ctx, "CREATE SCHEMA "+schema+"; CREATE TABLE "+schema+".victim (x int)"); err != nil {
			t.Fatal(err)
		}
		defer func() { _, _ = conn.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") }()
		_, createErr := conn.ExecContext(ctx, "CREATE TABLE "+schema+"."+quoteIdent(name)+" (x int)")
		rows, err := conn.QueryContext(ctx, `
SELECT relname FROM pg_class JOIN pg_namespace n ON n.oid = relnamespace
WHERE nspname = $1 ORDER BY relname COLLATE "C"`, schema)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		want := []string{"victim"}
		if createErr == nil {
			want = append(want, truncate(name))
			slices.Sort(want)
		}
		if !slices.Equal(got, want) {
			t.Errorf("CREATE TABLE %s (error %v): the schema holds %q, want %q", quoteIdent(name), createErr, got, want)
		}
	})
}

// truncate cuts name as PostgreSQL does an identifier: to at most 63 bytes, at a character boundary.
func truncate(name string) string {
	for len(name) > 63 {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	return name
}

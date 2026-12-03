// SPDX-License-Identifier: MIT

package sqlite

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// quoteSeeds are names that try to leave the quotes of an identifier.
var quoteSeeds = []string{
	`plain`, `a"b`, `"`, `""`, `"; DROP TABLE victim; --`, `x"); DROP TABLE victim; --`, `a" (y int); DROP TABLE victim; --`,
	`a'b`, "a`b", `[a]`, `a b`, "a\nb", "a\rb", "a\tb", `--`, `/*`, `*/`, `a;b`, `\`, `\"`,
	`victim`, `SELECT`, `日本語`, "\u200b", "a\x00b", "\x00", "x\"\x00; DROP TABLE victim", "\xff\xfe",
	strings.Repeat("a", 64), strings.Repeat("é", 40), `U&"x"`, `$1`, `?`, `:a`, `@a`,
}

// FuzzQuoteIdent checks that a name quoted by quoteIdent cannot leave its quotes: creating a
// table so named beside the table victim either fails and changes nothing, or creates one table
// whose name is exactly the name, and victim remains.
func FuzzQuoteIdent(f *testing.F) {
	for _, s := range quoteSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		db, err := sql.Open("sqlite", "file::memory:")
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		defer func() { _ = db.Close() }()
		ctx := t.Context()
		if _, err := db.ExecContext(ctx, "CREATE TABLE victim (x int)"); err != nil {
			t.Fatal(err)
		}
		_, createErr := db.ExecContext(ctx, "CREATE TABLE "+quoteIdent(name)+" (x int)")
		rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_schema ORDER BY name")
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
			want = append(want, name)
			slices.Sort(want)
		}
		if !slices.Equal(got, want) {
			t.Errorf("CREATE TABLE %s (error %v): the database holds %q, want %q", quoteIdent(name), createErr, got, want)
		}
	})
}

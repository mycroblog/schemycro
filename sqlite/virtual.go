// SPDX-License-Identifier: MIT

package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// shadowTables returns the names of the tables of the main database that virtual tables create
// to hold their rows, which PRAGMA table_list reports as shadow tables.
func shadowTables(ctx context.Context, conn *sql.Conn) (map[string]bool, error) {
	out := map[string]bool{}
	err := query(ctx, conn, `SELECT name FROM pragma_table_list WHERE schema = ? AND type = 'shadow'`, "main", func(rows *sql.Rows) error {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		out[name] = true
		return nil
	})
	return out, err
}

// parseVirtualTable reads the virtual table name from its CREATE VIRTUAL TABLE statement. It
// refuses a module other than FTS5.
func parseVirtualTable(name, stmt string) (*schemycro.VirtualTable, error) {
	ts, err := tokenize(stmt)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ts, func(t token) bool { return t.is("using") })
	if i < 0 || i+1 >= len(ts) {
		return nil, fmt.Errorf("not a CREATE VIRTUAL TABLE statement: %.60q", stmt)
	}
	v := &schemycro.VirtualTable{Name: name, Module: identName(ts[i+1]), Def: norm(ts), SQL: stmt}
	if v.Module != "fts5" {
		return nil, &schemycro.UnsupportedError{Kind: v.Module + " virtual table", Name: name}
	}
	if i+2 < len(ts) && ts[i+2].is("(") {
		end, err := group(ts, i+2)
		if err != nil {
			return nil, err
		}
		if args := ts[i+3 : end-1]; len(args) > 0 {
			for _, a := range split(args) {
				v.Arguments = append(v.Arguments, norm(a))
			}
		}
	}
	return v, nil
}

// contentTable returns the table whose rows the FTS5 table v indexes (its content option, an
// external content table), or "" when v holds its rows itself or holds none.
func contentTable(v *schemycro.VirtualTable) string {
	ts, err := tokenize(v.SQL)
	if err != nil {
		return ""
	}
	i := slices.IndexFunc(ts, func(t token) bool { return t.is("using") })
	if i < 0 || i+3 >= len(ts) {
		return ""
	}
	end, err := group(ts, i+2)
	if err != nil {
		return ""
	}
	for _, a := range split(ts[i+3 : end-1]) {
		if len(a) != 3 || !a[0].is("content") || !a[1].is("=") {
			continue
		}
		if a[2].str {
			return strings.ReplaceAll(a[2].text[1:len(a[2].text)-1], "''", "'")
		}
		return a[2].text
	}
	return ""
}

// virtualTables returns the statements that drop the virtual tables that changes drop or
// change, and those that create the ones they add or change. An FTS5 table with an external
// content table is then filled from it ('rebuild'): its triggers delete from it what the
// content table holds, which corrupts a table that does not hold it. replaced gets the virtual
// tables dropped, and reads the existing content tables that a rebuild reads in full.
func virtualTables(cur, des *schemycro.Schema, changes []schemycro.Change, replaced map[string]bool) (drop, create, reads []string) {
	for _, c := range changes {
		switch c.Kind {
		case schemycro.DropVirtualTable, schemycro.ChangeVirtualTable:
			drop = append(drop, "DROP TABLE "+quoteIdent(c.Table))
			replaced[c.Table] = true
		}
		switch c.Kind {
		case schemycro.AddVirtualTable, schemycro.ChangeVirtualTable:
			v := des.VirtualTable(c.Table)
			create = append(create, v.SQL)
			if content := contentTable(v); content != "" {
				create = append(create, "INSERT INTO "+quoteIdent(v.Name)+"("+quoteIdent(v.Name)+") VALUES('rebuild')")
				if t := tableNamed(cur, content); t != nil {
					reads = append(reads, t.Name)
				}
			}
		}
	}
	return drop, create, reads
}

// tableNamed returns the table of s whose name is name, ignoring case as SQLite does, or nil.
func tableNamed(s *schemycro.Schema, name string) *schemycro.Table {
	for _, t := range s.Tables {
		if strings.EqualFold(t.Name, name) {
			return t
		}
	}
	return nil
}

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

// inspectTrigger adds to s the trigger name on the table or view on, created by stmt.
func inspectTrigger(s *schemycro.Schema, name, on, stmt string) error {
	ts, err := tokenize(stmt)
	if err != nil {
		return err
	}
	u, err := uses(s, stmt, "")
	if err != nil {
		return err
	}
	tg := &schemycro.Trigger{Name: name, Def: norm(ts), SQL: stmt, Uses: u}
	if t := s.Table(on); t != nil {
		t.Triggers = append(t.Triggers, tg)
		return nil
	}
	if v := s.View(on); v != nil {
		v.Triggers = append(v.Triggers, tg)
		return nil
	}
	return fmt.Errorf("on unknown table %s", on)
}

// event returns the statement a trigger fires on: "insert", "update", or "delete".
func event(stmt string) (string, error) {
	ts, err := tokenize(stmt)
	if err != nil {
		return "", err
	}
	// CREATE [TEMP] TRIGGER [IF NOT EXISTS] name [BEFORE | AFTER | INSTEAD OF] event ...
	i := slices.IndexFunc(ts, func(t token) bool { return t.is("trigger") })
	if i < 0 {
		return "", fmt.Errorf("not a CREATE TRIGGER statement")
	}
	i++
	if i+2 < len(ts) && ts[i].is("if") && ts[i+1].is("not") && ts[i+2].is("exists") {
		i += 3
	}
	for _, t := range ts[i+1:] {
		for _, e := range []string{"insert", "update", "delete"} {
			if t.is(e) {
				return e, nil
			}
		}
	}
	return "", fmt.Errorf("no event in %q", stmt)
}

// compileTriggers prepares, without running, a statement that fires each trigger of s, so that
// SQLite compiles its body.
func compileTriggers(ctx context.Context, dev *sql.Conn, s *schemycro.Schema) error {
	// insert is the statement that fires the insert triggers of on.
	compile := func(on, insert string, columns []string, triggers []*schemycro.Trigger) error {
		for _, tg := range triggers {
			e, err := event(tg.SQL)
			if err != nil {
				return fmt.Errorf("trigger %s: %w", tg.Name, err)
			}
			var stmt string
			switch e {
			case "insert":
				stmt = insert
			case "update":
				set := make([]string, len(columns))
				for i, c := range columns {
					set[i] = quoteIdent(c) + " = " + quoteIdent(c)
				}
				stmt = "UPDATE " + quoteIdent(on) + " SET " + strings.Join(set, ", ")
			case "delete":
				stmt = "DELETE FROM " + quoteIdent(on)
			}
			p, err := dev.PrepareContext(ctx, stmt)
			if err != nil {
				return fmt.Errorf("trigger %s: %w", tg.Name, err)
			}
			if err := p.Close(); err != nil {
				return err
			}
		}
		return nil
	}
	for _, t := range s.Tables {
		var columns []string
		for _, c := range t.Columns {
			if c.Generated == "" {
				columns = append(columns, c.Name)
			}
		}
		// The insert names every column it may, so that it compiles no default.
		nulls := strings.TrimSuffix(strings.Repeat("NULL, ", len(columns)), ", ")
		quoted := make([]string, len(columns))
		for i, c := range columns {
			quoted[i] = quoteIdent(c)
		}
		insert := "INSERT INTO " + quoteIdent(t.Name) + " (" + strings.Join(quoted, ", ") + ") VALUES (" + nulls + ")"
		if err := compile(t.Name, insert, columns, t.Triggers); err != nil {
			return err
		}
	}
	for _, v := range s.Views {
		if len(v.Triggers) == 0 {
			continue
		}
		var columns []string
		err := query(ctx, dev, "SELECT name FROM pragma_table_info(?)", v.Name, func(rows *sql.Rows) error {
			var c string
			if err := rows.Scan(&c); err != nil {
				return err
			}
			columns = append(columns, c)
			return nil
		})
		if err != nil {
			return err
		}
		if err := compile(v.Name, "INSERT INTO "+quoteIdent(v.Name)+" "+selectAll(v.Name), columns, v.Triggers); err != nil {
			return err
		}
	}
	return nil
}

// triggers returns the statements that drop triggers, which run first, and those that create
// them, which run last. A trigger is dropped when it goes or changes, or when its text names a
// table that is rebuilt or dropped (replaced), or a view that is dropped (gone), its own
// included, as the rename of a rebuild checks every trigger. A trigger of des is created when it
// is new or changes, or when the current one is so dropped.
func triggers(cur, des *schemycro.Schema, replaced, gone map[string]bool) (drop, create []string) {
	goes := map[string]bool{} // by table or view, then name
	key := func(on, name string) string { return on + "\x00" + name }
	visit := func(on string, ts []*schemycro.Trigger, find func(string) *schemycro.Trigger) {
		for _, tg := range ts {
			d := find(tg.Name)
			if d == nil || d.Def != tg.Def || slices.ContainsFunc(tg.Uses, func(u schemycro.Use) bool {
				return replaced[u.Relation] || gone[u.Relation]
			}) {
				goes[key(on, tg.Name)] = true
				drop = append(drop, "DROP TRIGGER "+quoteIdent(tg.Name))
			}
		}
	}
	none := func(string) *schemycro.Trigger { return nil }
	for _, t := range cur.Tables {
		find := none
		if dt := des.Table(t.Name); dt != nil {
			find = dt.Trigger
		}
		visit(t.Name, t.Triggers, find)
	}
	for _, v := range cur.Views {
		find := none
		if dv := des.View(v.Name); dv != nil {
			find = dv.Trigger
		}
		visit(v.Name, v.Triggers, find)
	}
	made := func(on string, ts []*schemycro.Trigger, find func(string) *schemycro.Trigger) {
		for _, tg := range ts {
			if find(tg.Name) == nil || goes[key(on, tg.Name)] {
				create = append(create, tg.SQL)
			}
		}
	}
	for _, t := range des.Tables {
		find := none
		if ct := cur.Table(t.Name); ct != nil {
			find = ct.Trigger
		}
		made(t.Name, t.Triggers, find)
	}
	for _, v := range des.Views {
		find := none
		if cv := cur.View(v.Name); cv != nil {
			find = cv.Trigger
		}
		made(v.Name, v.Triggers, find)
	}
	return drop, create
}

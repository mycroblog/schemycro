// SPDX-License-Identifier: MIT

package sqlite

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/deporder"
	"github.com/mycroblog/schemycro/internal/diff"
)

// Plan implements schemycro.Dialect. A table whose only changes are new columns that ALTER TABLE
// ... ADD COLUMN can add, and indexes, gets those statements; the columns are added as written.
// Any other change of a table rebuilds it with the procedure of
// https://www.sqlite.org/lang_altertable.html#otheralter: create the new table under a scratch
// name from the desired statement, copy the rows of the columns both tables have, drop the old
// table, rename the new one, and create its indexes. Apply runs the plan with the foreign keys
// unenforced and checks them before it commits.
//
// SQLite has no ALTER VIEW, so a view that changes is dropped and created. As SQLite checks
// every view and trigger when a table is renamed, a rebuild needs the views and triggers that
// name the table gone: the plan drops them, and the views and triggers that name a view it
// drops, before the other statements, and creates them again after them. A trigger that changes
// is dropped and created too, as is one whose table is rebuilt or whose view is created again.
//
// A virtual table that changes is dropped and created again (see virtualTables), and the views
// and triggers that name it with it.
//
// The statements run in this order: drop those triggers; drop the views that go or change and
// those that read a table that is rebuilt or goes, dependents first; drop the indexes that
// change or go, drop the tables and the virtual tables that go or change; create, rebuild, and
// add columns to tables; create the virtual tables; create the indexes; create the views, each
// after the views it reads; then create the triggers.
func (d *Dialect) Plan(cur, des *schemycro.Schema) (*schemycro.Plan, error) {
	changes := diff.Changes(cur, des)
	byTable := map[string][]schemycro.Change{}
	var order []string
	gone := map[string]bool{}
	for _, c := range changes {
		switch c.Kind {
		case schemycro.DropView, schemycro.ChangeView:
			gone[c.Table] = true
			continue
		case schemycro.AddView, schemycro.AddTrigger, schemycro.DropTrigger, schemycro.ChangeTrigger,
			schemycro.AddVirtualTable, schemycro.DropVirtualTable, schemycro.ChangeVirtualTable:
			continue
		}
		if _, ok := byTable[c.Table]; !ok {
			order = append(order, c.Table)
		}
		byTable[c.Table] = append(byTable[c.Table], c)
	}
	var dropIdx, dropTables, tables, addIdx []string
	// The tables that are rebuilt or dropped.
	replaced := map[string]bool{}
	// blocking holds the tables that stay and that the plan rebuilds or reads in full: to
	// rebuild them, to build an index, or to check the constraint of a column it adds.
	blocking := map[string]bool{}
	for _, name := range order {
		cs := byTable[name]
		ct, dt := cur.Table(name), des.Table(name)
		switch {
		case ct == nil:
			tables = append(tables, dt.SQL)
			for _, i := range dt.Indexes {
				addIdx = append(addIdx, i.SQL)
			}
			continue
		case dt == nil:
			dropTables = append(dropTables, "DROP TABLE "+quoteIdent(name))
			replaced[name] = true
			continue
		}
		if rebuild(cs, dt) {
			replaced[name], blocking[name] = true, true
			stmts, err := rebuildTable(ct, dt)
			if err != nil {
				return nil, err
			}
			tables = append(tables, stmts...)
			for _, i := range dt.Indexes {
				addIdx = append(addIdx, i.SQL)
			}
			continue
		}
		for _, c := range cs {
			switch c.Kind {
			case schemycro.DropIndex:
				dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(c.Object))
			case schemycro.ChangeIndex, schemycro.ChangeUniqueIndex:
				dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(c.Object))
				addIdx = append(addIdx, dt.Index(c.Object).SQL)
				blocking[name] = true
			case schemycro.AddIndex, schemycro.AddUniqueIndex:
				addIdx = append(addIdx, dt.Index(c.Object).SQL)
				blocking[name] = true
			case schemycro.AddCheck:
				// ADD COLUMN checks the rows against a CHECK constraint of the new column.
				blocking[name] = true
			}
		}
		for _, col := range dt.Columns {
			if ct.Column(col.Name) == nil {
				tables = append(tables, "ALTER TABLE "+quoteIdent(name)+" ADD COLUMN "+col.SQL)
			}
		}
	}
	dropVirtual, createVirtual, reads := virtualTables(cur, des, changes, replaced)
	for _, t := range reads {
		blocking[t] = true
	}
	dropViews, createViews := views(cur, des, gone, replaced)
	dropTriggers, createTriggers := triggers(cur, des, replaced, gone)
	stmts := slices.Concat(dropTriggers, dropViews, dropIdx, dropTables, dropVirtual, tables, createVirtual, addIdx, createViews, createTriggers)
	return &schemycro.Plan{Changes: changes, Statements: stmts, Blocking: slices.Sorted(maps.Keys(blocking))}, nil
}

// views returns the statements that drop and create views. gone holds the views that are
// dropped or changed, and replaced the tables that are rebuilt or dropped; a view that reads one
// of those, or a view that goes, goes too.
func views(cur, des *schemycro.Schema, gone, replaced map[string]bool) (drop, create []string) {
	for more := true; more; {
		more = false
		for _, v := range cur.Views {
			if gone[v.Name] {
				continue
			}
			for _, u := range v.Uses {
				if replaced[u.Relation] || gone[u.Relation] {
					gone[v.Name], more = true, true
					break
				}
			}
		}
	}
	dropOrder := deporder.Views(cur.Views, gone)
	for i := len(dropOrder) - 1; i >= 0; i-- {
		drop = append(drop, "DROP VIEW "+quoteIdent(dropOrder[i].Name))
	}
	made := map[string]bool{}
	for _, v := range des.Views {
		if cur.View(v.Name) == nil || gone[v.Name] {
			made[v.Name] = true
		}
	}
	for _, v := range deporder.Views(des.Views, made) {
		create = append(create, v.SQL)
	}
	return drop, create
}

// rebuild reports whether the changes cs of the table dt need the table rebuilt: any change
// other than an index or a column that ALTER TABLE ... ADD COLUMN can add, with the CHECK and
// foreign-key constraints written on that column.
func rebuild(cs []schemycro.Change, dt *schemycro.Table) bool {
	added := map[string]bool{}
	for _, c := range cs {
		if c.Kind == schemycro.AddColumn {
			added[c.Object] = true
		}
	}
	for _, c := range cs {
		switch c.Kind {
		case schemycro.AddIndex, schemycro.AddUniqueIndex, schemycro.DropIndex, schemycro.ChangeIndex, schemycro.ChangeUniqueIndex:
		case schemycro.AddColumn:
			if !addable(dt, dt.Column(c.Object)) {
				return true
			}
		case schemycro.AddCheck, schemycro.AddForeignKey:
			k := dt.Constraint(constraintKey(dt, c))
			if k == nil || k.Column == "" || !added[k.Column] {
				return true
			}
		default:
			return true
		}
	}
	return false
}

// constraintKey finds the key of the constraint of dt that the change c adds.
func constraintKey(dt *schemycro.Table, c schemycro.Change) string {
	for _, k := range dt.Constraints {
		if k.Def == c.To && (k.Name == c.Object || k.Column == c.Object) {
			return k.Key()
		}
	}
	return ""
}

// addable reports whether ALTER TABLE ... ADD COLUMN can add the column c of dt
// (https://www.sqlite.org/lang_altertable.html#altertabaddcol): it is not a primary key or
// unique; its default is not CURRENT_TIME, CURRENT_DATE, CURRENT_TIMESTAMP, or an expression in
// parentheses; a NOT NULL column has a default other than NULL; a foreign key has none; and it
// is not a stored generated column.
func addable(dt *schemycro.Table, c *schemycro.Column) bool {
	for _, k := range dt.Constraints {
		if k.Column == c.Name && (k.Kind == schemycro.PrimaryKey || k.Kind == schemycro.Unique) {
			return false
		}
		if k.Column == c.Name && k.Kind == schemycro.ForeignKey && c.Default != "" && c.Default != "null" {
			return false
		}
	}
	switch {
	case c.Generated != "":
		return !c.GeneratedStored
	case strings.HasPrefix(c.Default, "("), c.Default == "current_time", c.Default == "current_date", c.Default == "current_timestamp":
		return false
	case c.NotNull && (c.Default == "" || c.Default == "null"):
		return false
	}
	return true
}

// rowidName returns the name by which the rebuild of ct as dt copies the rowid of each row, so
// that the rows keep it, as an FTS5 table whose content table it is indexes the rows by it: the
// first of rowid, _rowid_ and oid that names no column. It is "" when either table is WITHOUT
// ROWID, or when columns take all three names.
func rowidName(ct, dt *schemycro.Table) string {
	for _, t := range []*schemycro.Table{ct, dt} {
		if slices.Contains(strings.Split(t.Options, ", "), "without rowid") {
			return ""
		}
	}
	for _, name := range []string{"rowid", "_rowid_", "oid"} {
		if ct.Column(name) == nil && dt.Column(name) == nil {
			return name
		}
	}
	return ""
}

// rebuildTable returns the statements that rebuild the table ct as dt, keeping the rowid of
// each row (see rowidName).
func rebuildTable(ct, dt *schemycro.Table) ([]string, error) {
	tmp := "schemycro_new_" + dt.Name
	parsed, err := parseCreateTable(dt.SQL)
	if err != nil {
		return nil, fmt.Errorf("table %s: %w", dt.Name, err)
	}
	create := dt.SQL[:parsed.name.start] + quoteIdent(tmp) + dt.SQL[parsed.name.end:]
	var cols []string
	if rowid := rowidName(ct, dt); rowid != "" {
		cols = append(cols, rowid)
	}
	for _, c := range dt.Columns {
		if ct.Column(c.Name) != nil && c.Generated == "" {
			cols = append(cols, quoteIdent(c.Name))
		}
	}
	stmts := []string{create}
	if len(cols) > 0 {
		list := strings.Join(cols, ", ")
		stmts = append(stmts, "INSERT INTO "+quoteIdent(tmp)+" ("+list+") SELECT "+list+" FROM "+quoteIdent(dt.Name))
	}
	return append(stmts,
		"DROP TABLE "+quoteIdent(dt.Name),
		"ALTER TABLE "+quoteIdent(tmp)+" RENAME TO "+quoteIdent(dt.Name),
	), nil
}

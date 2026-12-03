// SPDX-License-Identifier: MIT

package postgres

import (
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// Plan implements schemycro.Dialect. The statements run in this order, so that each one is
// valid when it runs:
//
//  0. the views that go, or that the plan drops to create again, are dropped (see views);
//  1. the foreign keys that change or go, those that reference a table whose keys or column
//     types change, and those between tables that go, are dropped, one ALTER TABLE per table;
//  2. the indexes that change or go are dropped;
//  3. the tables that go are dropped;
//  4. each table that stays gets one ALTER TABLE with all its other actions: drop constraints,
//     drop columns, change columns (a type change casts the values with USING), add columns,
//     add constraints;
//  5. the new tables are created, with their constraints other than foreign keys;
//  6. the new and changed indexes are created;
//  7. the foreign keys are added, one ALTER TABLE per table;
//  8. the views are created or replaced.
//
// A changed primary key or unique constraint that foreign keys reference is thus dropped and
// recreated between the drop and the re-creation of those foreign keys.
func (d *Dialect) Plan(cur, des *schemycro.Schema) (*schemycro.Plan, error) {
	changes := schemycro.Diff(cur, des)
	p := planner{cur: cur, des: des, changes: changes}
	p.foreignKeys()
	var (
		dropIdx, dropTables, create, addIdx []string
		alter                               = map[string][]string{}
	)
	for _, dt := range des.Tables {
		// The indexes that dropping a regenerated column drops are created again.
		if ct := cur.Table(dt.Name); ct != nil && len(regenerated(ct, dt)) > 0 {
			for _, i := range ct.Indexes {
				if di := dt.Index(i.Name); di != nil && di.Def == i.Def && di.Unique == i.Unique {
					dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(i.Name))
					addIdx = append(addIdx, di.Def)
				}
			}
		}
	}
	for _, c := range changes {
		ct, dt := cur.Table(c.Table), des.Table(c.Table)
		switch c.Kind {
		case schemycro.DropTable:
			dropTables = append(dropTables, "DROP TABLE "+quoteIdent(c.Table))
		case schemycro.AddTable:
			create = append(create, createTable(dt))
			for _, i := range dt.Indexes {
				addIdx = append(addIdx, i.Def)
			}
		case schemycro.DropIndex:
			dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(c.Object))
		case schemycro.ChangeIndex, schemycro.ChangeUniqueIndex:
			dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(c.Object))
			addIdx = append(addIdx, dt.Index(c.Object).Def)
		case schemycro.AddIndex, schemycro.AddUniqueIndex:
			addIdx = append(addIdx, dt.Index(c.Object).Def)
		case schemycro.AddView, schemycro.DropView, schemycro.ChangeView:
			// See views.
		default:
			if _, ok := alter[c.Table]; !ok {
				alter[c.Table] = alterTable(ct, dt)
			}
		}
	}
	dropViews, createViews := p.views()
	stmts := dropViews
	stmts = append(stmts, p.alterAll(cur, p.dropFK)...)
	stmts = append(stmts, dropIdx...)
	stmts = append(stmts, dropTables...)
	for _, t := range des.Tables {
		if actions := alter[t.Name]; len(actions) > 0 {
			stmts = append(stmts, alterStmt(t.Name, actions))
		}
	}
	stmts = append(stmts, create...)
	stmts = append(stmts, addIdx...)
	stmts = append(stmts, p.alterAll(des, p.addFK)...)
	stmts = append(stmts, createViews...)
	return &schemycro.Plan{Changes: changes, Statements: stmts}, nil
}

type planner struct {
	cur, des      *schemycro.Schema
	changes       []schemycro.Change
	dropFK, addFK map[string][]string
}

// foreignKeys decides which foreign keys are dropped before the other statements and which are
// added after them.
func (p *planner) foreignKeys() {
	p.dropFK, p.addFK = map[string][]string{}, map[string][]string{}
	// The tables whose keys, or the columns under them, change: the foreign keys that reference
	// them are dropped and added again.
	keyed := map[string]bool{}
	dropped := map[string]bool{}
	for _, c := range p.changes {
		switch c.Kind {
		case schemycro.DropTable:
			dropped[c.Table] = true
		case schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey, schemycro.DropUnique, schemycro.ChangeUnique,
			schemycro.DropIndex, schemycro.ChangeIndex, schemycro.ChangeUniqueIndex,
			schemycro.ChangeColumnType, schemycro.ChangeColumnCollation, schemycro.DropColumn:
			keyed[c.Table] = true
		}
	}
	for _, ct := range p.cur.Tables {
		if dt := p.des.Table(ct.Name); dt != nil && len(regenerated(ct, dt)) > 0 {
			keyed[ct.Name] = true
		}
	}
	readded := map[string]bool{}
	for _, ct := range p.cur.Tables {
		dt := p.des.Table(ct.Name)
		if dt == nil {
			// A table that goes keeps its foreign keys until it goes, except those that
			// reference another table that goes: the tables may reference each other.
			for _, k := range ct.Constraints {
				if k.Kind == schemycro.ForeignKey && k.References != ct.Name && dropped[k.References] {
					p.dropFK[ct.Name] = append(p.dropFK[ct.Name], "DROP CONSTRAINT "+quoteIdent(k.Name))
				}
			}
			continue
		}
		regen := len(regenerated(ct, dt)) > 0
		for _, k := range ct.Constraints {
			if k.Kind != schemycro.ForeignKey {
				continue
			}
			dk := dt.Constraint(k.Key())
			same := dk != nil && dk.Kind == k.Kind && dk.Def == k.Def && dk.References == k.References
			if same && !regen && !keyed[k.References] && !dropped[k.References] {
				continue
			}
			p.dropFK[ct.Name] = append(p.dropFK[ct.Name], "DROP CONSTRAINT "+quoteIdent(k.Name))
			if same {
				p.addFK[ct.Name] = append(p.addFK[ct.Name], addConstraint(dk))
				readded[ct.Name+"."+k.Name] = true
			}
		}
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		for _, k := range dt.Constraints {
			if k.Kind != schemycro.ForeignKey || readded[dt.Name+"."+k.Name] {
				continue
			}
			if ct != nil {
				if ck := ct.Constraint(k.Key()); ck != nil && ck.Kind == k.Kind && ck.Def == k.Def && ck.References == k.References {
					continue
				}
			}
			p.addFK[dt.Name] = append(p.addFK[dt.Name], addConstraint(k))
		}
	}
}

// alterAll makes one ALTER TABLE per table of actions, in the order of the tables of s.
func (p *planner) alterAll(s *schemycro.Schema, actions map[string][]string) []string {
	var out []string
	for _, t := range s.Tables {
		if a := actions[t.Name]; len(a) > 0 {
			out = append(out, alterStmt(t.Name, a))
		}
	}
	return out
}

func alterStmt(table string, actions []string) string {
	return "ALTER TABLE " + quoteIdent(table) + "\n  " + strings.Join(actions, ",\n  ")
}

func addConstraint(k *schemycro.Constraint) string {
	return "ADD CONSTRAINT " + quoteIdent(k.Name) + " " + k.Def
}

// alterTable returns the actions that bring the table ct to dt, other than those on foreign
// keys and indexes.
func alterTable(ct, dt *schemycro.Table) []string {
	var drop, cols, add, addCons []string
	regen := regenerated(ct, dt)
	for _, k := range ct.Constraints {
		if k.Kind == schemycro.ForeignKey {
			continue
		}
		if dk := dt.Constraint(k.Key()); dk == nil || dk.Kind != k.Kind || dk.Def != k.Def || len(regen) > 0 {
			drop = append(drop, "DROP CONSTRAINT "+quoteIdent(k.Name))
		}
	}
	for _, c := range ct.Columns {
		if dt.Column(c.Name) == nil {
			drop = append(drop, "DROP COLUMN "+quoteIdent(c.Name))
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			add = append(add, "ADD COLUMN "+columnDef(dc))
			continue
		}
		col := "ALTER COLUMN " + quoteIdent(dc.Name) + " "
		if regen[dc.Name] {
			drop = append(drop, "DROP COLUMN "+quoteIdent(dc.Name))
			add = append(add, "ADD COLUMN "+columnDef(dc))
			continue
		}
		if cc.Generated != dc.Generated || cc.GeneratedStored != dc.GeneratedStored {
			switch {
			case cc.Generated != "" && dc.Generated != "" && cc.GeneratedStored == dc.GeneratedStored:
				cols = append(cols, col+"SET EXPRESSION AS ("+dc.Generated+")")
			default:
				// The column keeps its values and becomes an ordinary one.
				cols = append(cols, col+"DROP EXPRESSION")
				cols = append(cols, columnAttrs(cc, dc)...)
			}
			continue
		}
		cols = append(cols, columnAttrs(cc, dc)...)
	}
	for _, k := range dt.Constraints {
		if k.Kind == schemycro.ForeignKey {
			continue
		}
		if ck := ct.Constraint(k.Key()); ck == nil || ck.Kind != k.Kind || ck.Def != k.Def || len(regen) > 0 {
			addCons = append(addCons, addConstraint(k))
		}
	}
	return slices.Concat(drop, cols, add, addCons)
}

// columnAttrs returns the actions that change the type, collation, nullability, and default of
// the column cc into dc.
func columnAttrs(cc, dc *schemycro.Column) []string {
	var cols []string
	col := "ALTER COLUMN " + quoteIdent(dc.Name) + " "
	defaultDone := false
	if cc.Type != dc.Type || cc.Collation != dc.Collation {
		// A collation clause only where it is needed: when the type changes, the column
		// takes the default collation of the new type, and a type without collations
		// refuses the clause.
		coll := ""
		switch {
		case dc.Collation != "":
			coll = " COLLATE " + quoteIdent(dc.Collation)
		case cc.Type == dc.Type:
			coll = ` COLLATE "default"`
		}
		// The default is dropped around the change, as it may not cast to the new type.
		if cc.Default != "" {
			cols = append(cols, col+"DROP DEFAULT")
		}
		cols = append(cols, col+"TYPE "+dc.Type+coll+" USING "+quoteIdent(dc.Name)+"::"+dc.Type)
		if dc.Default != "" {
			cols = append(cols, col+"SET DEFAULT "+dc.Default)
		}
		defaultDone = true
	}
	switch {
	case !cc.NotNull && dc.NotNull:
		cols = append(cols, col+"SET NOT NULL")
	case cc.NotNull && !dc.NotNull:
		cols = append(cols, col+"DROP NOT NULL")
	}
	if !defaultDone && cc.Default != dc.Default {
		if dc.Default != "" {
			cols = append(cols, col+"SET DEFAULT "+dc.Default)
		} else {
			cols = append(cols, col+"DROP DEFAULT")
		}
	}
	return cols
}

// regenerated returns the columns of the table that the plan drops and adds again: those whose
// generation changes in a way SET EXPRESSION and DROP EXPRESSION cannot make, and the generated
// columns that read a column whose type or collation changes, as PostgreSQL refuses that change
// while they exist. Dropping a column drops the indexes and constraints that use it, so when the
// set is not empty the plan drops and recreates all those of the table.
func regenerated(ct, dt *schemycro.Table) map[string]bool {
	out := map[string]bool{}
	retyped := map[string]bool{}
	for _, dc := range dt.Columns {
		if cc := ct.Column(dc.Name); cc != nil && (cc.Type != dc.Type || cc.Collation != dc.Collation) {
			retyped[dc.Name] = true
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			continue
		}
		if cc.Generated != "" && dc.Generated != "" && slices.ContainsFunc(cc.Uses, func(u string) bool { return retyped[u] }) {
			out[dc.Name] = true
			continue
		}
		if cc.Generated == dc.Generated && cc.GeneratedStored == dc.GeneratedStored {
			continue
		}
		setExpr := cc.Generated != "" && dc.Generated != "" && cc.GeneratedStored == dc.GeneratedStored
		dropExpr := cc.Generated != "" && cc.GeneratedStored && dc.Generated == ""
		if !setExpr && !dropExpr {
			out[dc.Name] = true
		}
	}
	return out
}

func createTable(t *schemycro.Table) string {
	var defs []string
	for _, c := range t.Columns {
		defs = append(defs, columnDef(c))
	}
	for _, k := range t.Constraints {
		if k.Kind != schemycro.ForeignKey {
			defs = append(defs, "CONSTRAINT "+quoteIdent(k.Name)+" "+k.Def)
		}
	}
	return "CREATE TABLE " + quoteIdent(t.Name) + " (\n  " + strings.Join(defs, ",\n  ") + "\n)"
}

func columnDef(c *schemycro.Column) string {
	var b strings.Builder
	b.WriteString(quoteIdent(c.Name) + " " + c.Type)
	if c.Collation != "" {
		b.WriteString(" COLLATE " + quoteIdent(c.Collation))
	}
	switch {
	case c.Generated != "" && c.GeneratedStored:
		b.WriteString(" GENERATED ALWAYS AS (" + c.Generated + ") STORED")
	case c.Generated != "":
		b.WriteString(" GENERATED ALWAYS AS (" + c.Generated + ") VIRTUAL")
	case c.Default != "":
		b.WriteString(" DEFAULT " + c.Default)
	}
	if c.NotNull {
		b.WriteString(" NOT NULL")
	}
	return b.String()
}

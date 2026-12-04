// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectTriggers reads the triggers of the tables and views of the schema s.Name into s, other
// than the internal ones, such as those of foreign keys, with the columns and the function they
// use.
func inspectTriggers(ctx context.Context, q querier, s *schemycro.Schema) error {
	owner := func(on string) *[]*schemycro.Trigger {
		if t := s.Table(on); t != nil {
			return &t.Triggers
		}
		if v := s.View(on); v != nil {
			return &v.Triggers
		}
		return nil
	}
	find := func(on, name string) *schemycro.Trigger {
		if ts := owner(on); ts != nil {
			for _, tg := range *ts {
				if tg.Name == name {
					return tg
				}
			}
		}
		return nil
	}
	err := scan(ctx, q, `
SELECT c.relname, tg.tgname, pg_get_triggerdef(tg.oid), quote_ident(n.nspname),
       CASE tg.tgenabled WHEN 'D' THEN 'disabled' WHEN 'R' THEN 'replica' WHEN 'A' THEN 'always' ELSE '' END
FROM pg_trigger tg JOIN pg_class c ON c.oid = tg.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p', 'v') AND NOT tg.tgisinternal AND tg.tgparentid = 0
ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		var on, qualifier string
		tg := &schemycro.Trigger{}
		if err := rows.Scan(&on, &tg.Name, &tg.Def, &qualifier, &tg.Enabled); err != nil {
			return err
		}
		// pg_get_triggerdef qualifies the table whatever the search path.
		tg.Def = strings.Replace(tg.Def, " ON "+qualifier+".", " ON ", 1)
		if ts := owner(on); ts != nil {
			*ts = append(*ts, tg)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT c.relname, tg.tgname, COALESCE(a.attname, ''),
       COALESCE(p.proname || '(' || oidvectortypes(p.proargtypes) || ')', '')
FROM pg_trigger tg
JOIN pg_class c ON c.oid = tg.tgrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_depend d ON d.classid = 'pg_trigger'::regclass AND d.objid = tg.oid AND d.deptype = 'n'
LEFT JOIN pg_attribute a ON d.refclassid = 'pg_class'::regclass AND a.attrelid = d.refobjid
  AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
LEFT JOIN pg_proc p ON d.refclassid = 'pg_proc'::regclass AND p.oid = d.refobjid AND p.pronamespace = n.oid
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p', 'v') AND NOT tg.tgisinternal AND tg.tgparentid = 0
ORDER BY 1, 2, 3, 4`, s.Name, func(rows *sql.Rows) error {
		var on, name, column, function string
		if err := rows.Scan(&on, &name, &column, &function); err != nil {
			return err
		}
		tg := find(on, name)
		switch {
		case tg == nil:
		case column != "":
			tg.Uses = append(tg.Uses, schemycro.Use{Relation: on, Column: column})
		case function != "":
			tg.DependsOn = append(tg.DependsOn, function)
		}
		return nil
	})
}

// triggers returns the statements that drop the triggers objects decided to drop, which run
// first, and those that create triggers, which run last: those that are new or change, and those
// that the plan drops, or that go with their table or view, and that des has. A trigger then
// gets its enabled state when it differs from the one it has.
func (p *planner) triggers() (drop, create []string) {
	type owner struct {
		name     string
		triggers []*schemycro.Trigger
	}
	owners := func(s *schemycro.Schema) []owner {
		var out []owner
		for _, t := range s.Tables {
			out = append(out, owner{t.Name, t.Triggers})
		}
		for _, v := range s.Views {
			out = append(out, owner{v.Name, v.Triggers})
		}
		return out
	}
	for _, o := range owners(p.cur) {
		for _, tg := range o.triggers {
			if p.goneTriggers[triggerKey(o.name, tg.Name)] {
				drop = append(drop, "DROP TRIGGER "+quoteIdent(tg.Name)+" ON "+quoteIdent(o.name))
			}
		}
	}
	for _, o := range owners(p.des) {
		for _, tg := range o.triggers {
			c := p.curTrigger(o.name, tg.Name)
			if c == nil || c.Def != tg.Def || p.goneTriggers[triggerKey(o.name, tg.Name)] {
				create = append(create, tg.Def)
				c = &schemycro.Trigger{}
			}
			if c.Enabled != tg.Enabled {
				create = append(create, "ALTER TABLE "+quoteIdent(o.name)+" "+enable(tg.Enabled)+" TRIGGER "+quoteIdent(tg.Name))
			}
		}
	}
	return drop, create
}

// enable returns the action of ALTER TABLE that makes a trigger fire as Trigger.Enabled says.
func enable(state string) string {
	switch state {
	case "disabled":
		return "DISABLE"
	case "replica":
		return "ENABLE REPLICA"
	case "always":
		return "ENABLE ALWAYS"
	}
	return "ENABLE"
}

// curTrigger returns the trigger name on the table or view on of the current schema, or nil.
func (p *planner) curTrigger(on, name string) *schemycro.Trigger {
	if t := p.cur.Table(on); t != nil {
		return t.Trigger(name)
	}
	if v := p.cur.View(on); v != nil {
		return v.Trigger(name)
	}
	return nil
}

func triggerKey(on, name string) string { return on + "\x00" + name }

// decideTriggers fills p.goneTriggers with the current triggers the plan drops: those that go
// or change, those on a table or view that goes or that the plan drops, those that use a
// column in blocked, and those that execute a function that goes.
func (p *planner) decideTriggers(droppedTable map[string]bool, blocked map[string]map[string]bool) {
	p.goneTriggers = map[string]bool{}
	desTrigger := func(on, name string) *schemycro.Trigger {
		if t := p.des.Table(on); t != nil {
			return t.Trigger(name)
		}
		if v := p.des.View(on); v != nil {
			return v.Trigger(name)
		}
		return nil
	}
	visit := func(on string, ts []*schemycro.Trigger, ownerGoes bool) {
		for _, tg := range ts {
			d := desTrigger(on, tg.Name)
			if ownerGoes || d == nil || d.Def != tg.Def || p.calls(tg.DependsOn, p.goneFns) ||
				slices.ContainsFunc(tg.Uses, func(u schemycro.Use) bool { return blocked[u.Relation][u.Column] }) {
				p.goneTriggers[triggerKey(on, tg.Name)] = true
			}
		}
	}
	for _, t := range p.cur.Tables {
		visit(t.Name, t.Triggers, droppedTable[t.Name])
	}
	for _, v := range p.cur.Views {
		visit(v.Name, v.Triggers, p.goneViews[v.Name])
	}
}

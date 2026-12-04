// SPDX-License-Identifier: MIT

package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectStatistics reads the extended statistics objects of the schema's tables into s, with
// the columns they use.
func inspectStatistics(ctx context.Context, q querier, s *schemycro.Schema) error {
	find := func(table, name string) *schemycro.Statistics {
		if t := s.Table(table); t != nil {
			for _, st := range t.Statistics {
				if st.Name == name {
					return st
				}
			}
		}
		return nil
	}
	err := scan(ctx, q, `
SELECT c.relname, x.stxname, pg_get_statisticsobjdef(x.oid), COALESCE(x.stxstattarget::text, ''),
       quote_ident(n.nspname)
FROM pg_statistic_ext x JOIN pg_class c ON c.oid = x.stxrelid JOIN pg_namespace n ON n.oid = x.stxnamespace
WHERE n.nspname = $1 AND `+own("c")+` ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		var table, qualifier string
		st := &schemycro.Statistics{}
		if err := rows.Scan(&table, &st.Name, &st.Def, &st.Target, &qualifier); err != nil {
			return err
		}
		// pg_get_statisticsobjdef qualifies the name whatever the search path.
		st.Def = strings.Replace(st.Def, "STATISTICS "+qualifier+".", "STATISTICS ", 1)
		if t := s.Table(table); t != nil {
			t.Statistics = append(t.Statistics, st)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT c.relname, x.stxname, a.attname
FROM pg_statistic_ext x
JOIN pg_class c ON c.oid = x.stxrelid
JOIN pg_namespace n ON n.oid = x.stxnamespace
JOIN pg_depend d ON d.classid = 'pg_statistic_ext'::regclass AND d.objid = x.oid
  AND d.refclassid = 'pg_class'::regclass AND d.refobjid = x.stxrelid AND d.refobjsubid > 0
JOIN pg_attribute a ON a.attrelid = x.stxrelid AND a.attnum = d.refobjsubid
WHERE n.nspname = $1 ORDER BY 1, 2, 3`, s.Name, func(rows *sql.Rows) error {
		var table, name, column string
		if err := rows.Scan(&table, &name, &column); err != nil {
			return err
		}
		if st := find(table, name); st != nil {
			st.Uses = append(st.Uses, column)
		}
		return nil
	})
}

// statistics returns the statements that drop extended statistics objects, which run first, and
// those that create them and set their statistics targets, which run after the options of the
// tables. An object is dropped and created again when it changes its definition, or uses a
// column that the plan drops, adds again, or changes the type of (which resets its target), or
// calls a function that the plan changes; one whose table goes is dropped.
func (p *planner) statistics() (drop, create []string) {
	changed := map[string]map[string]bool{} // columns whose type or collation change, by table
	for _, c := range p.changes {
		switch c.Kind {
		case schemycro.DropColumn, schemycro.ChangeColumnType, schemycro.ChangeColumnCollation:
			if changed[c.Table] == nil {
				changed[c.Table] = map[string]bool{}
			}
			changed[c.Table][c.Object] = true
		}
	}
	gone := map[string]bool{}
	for _, ct := range p.cur.Tables {
		dt := p.des.Table(ct.Name)
		for _, st := range ct.Statistics {
			var ds *schemycro.Statistics
			if dt != nil {
				ds = findStatistics(dt.Statistics, st.Name)
			}
			uses := slices.ContainsFunc(st.Uses, func(c string) bool {
				return changed[ct.Name][c] || p.added[ct.Name][c]
			})
			if ds == nil || ds.Def != st.Def || uses || p.calls(st.DependsOn, p.goneFns) || p.calls(st.DependsOn, p.replacedFns) {
				gone[ct.Name+"."+st.Name] = true
				drop = append(drop, "DROP STATISTICS "+quoteIdent(st.Name))
			}
		}
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		for _, ds := range dt.Statistics {
			var cs *schemycro.Statistics
			if ct != nil && !gone[ct.Name+"."+ds.Name] {
				cs = findStatistics(ct.Statistics, ds.Name)
			}
			if cs == nil {
				create = append(create, ds.Def)
				cs = &schemycro.Statistics{}
			}
			if cs.Target != ds.Target {
				create = append(create, "ALTER STATISTICS "+quoteIdent(ds.Name)+" SET STATISTICS "+cmp.Or(ds.Target, "DEFAULT"))
			}
		}
	}
	return drop, create
}

func findStatistics(ss []*schemycro.Statistics, name string) *schemycro.Statistics {
	for _, s := range ss {
		if s.Name == name {
			return s
		}
	}
	return nil
}

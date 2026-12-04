// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectRules reads the rules of the schema's tables and views, other than those that define
// the views' queries, into s, with the tables, views and columns they read.
func inspectRules(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT c.relname, rw.rulename, pg_get_ruledef(rw.oid), quote_ident(n.nspname)
FROM pg_rewrite rw JOIN pg_class c ON c.oid = rw.ev_class JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'v') AND rw.rulename <> '_RETURN'
ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		var on, qualifier string
		r := &schemycro.Rule{}
		if err := rows.Scan(&on, &r.Name, &r.Def, &qualifier); err != nil {
			return err
		}
		// pg_get_ruledef qualifies the table or view whatever the search path.
		r.Def = strings.TrimSuffix(strings.Replace(r.Def, " TO "+qualifier+".", " TO ", 1), ";")
		if t := s.Table(on); t != nil {
			t.Rules = append(t.Rules, r)
		} else if v := s.View(on); v != nil {
			v.Rules = append(v.Rules, r)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT DISTINCT c.relname, rw.rulename, r.relname, COALESCE(a.attname, '')
FROM pg_rewrite rw
JOIN pg_class c ON c.oid = rw.ev_class
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = rw.oid AND d.refclassid = 'pg_class'::regclass
JOIN pg_class r ON r.oid = d.refobjid AND r.relnamespace = n.oid
LEFT JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
WHERE n.nspname = $1 AND rw.rulename <> '_RETURN' ORDER BY 1, 2, 3, 4`, s.Name, func(rows *sql.Rows) error {
		var on, name string
		var u schemycro.Use
		if err := rows.Scan(&on, &name, &u.Relation, &u.Column); err != nil {
			return err
		}
		if r := findRule(rulesOf(s, on), name); r != nil {
			r.Uses = append(r.Uses, u)
		}
		return nil
	})
}

// rulesOf returns the rules of the table or view of s named on.
func rulesOf(s *schemycro.Schema, on string) []*schemycro.Rule {
	if t := s.Table(on); t != nil {
		return t.Rules
	}
	if v := s.View(on); v != nil {
		return v.Rules
	}
	return nil
}

func findRule(rules []*schemycro.Rule, name string) *schemycro.Rule {
	for _, r := range rules {
		if r.Name == name {
			return r
		}
	}
	return nil
}

// decideRules fills p.goneRules: the rules that go, that read what reads reports the plan drops
// or changes (a rule uses its own table or view, so this holds the rules whose table or view goes
// or is created again), or that call a function the plan drops.
func (p *planner) decideRules(reads func([]schemycro.Use) bool) {
	p.goneRules = map[string]bool{}
	visit := func(on string, rules []*schemycro.Rule) {
		for _, r := range rules {
			if findRule(rulesOf(p.des, on), r.Name) == nil || reads(r.Uses) || p.calls(r.DependsOn, p.goneFns) {
				p.goneRules[triggerKey(on, r.Name)] = true
			}
		}
	}
	for _, t := range p.cur.Tables {
		visit(t.Name, t.Rules)
	}
	for _, v := range p.cur.Views {
		visit(v.Name, v.Rules)
	}
}

// rules returns the statements that drop the rules decideRules decided to drop, which run first,
// and those that create rules, or replace those that change, which run last.
func (p *planner) rules() (drop, create []string) {
	type owner struct {
		name  string
		rules []*schemycro.Rule
	}
	owners := func(s *schemycro.Schema) []owner {
		var out []owner
		for _, t := range s.Tables {
			out = append(out, owner{t.Name, t.Rules})
		}
		for _, v := range s.Views {
			out = append(out, owner{v.Name, v.Rules})
		}
		return out
	}
	for _, o := range owners(p.cur) {
		for _, r := range o.rules {
			if p.goneRules[triggerKey(o.name, r.Name)] {
				drop = append(drop, "DROP RULE "+quoteIdent(r.Name)+" ON "+quoteIdent(o.name))
			}
		}
	}
	for _, o := range owners(p.des) {
		for _, r := range o.rules {
			var c *schemycro.Rule
			if !p.goneRules[triggerKey(o.name, r.Name)] {
				c = findRule(rulesOf(p.cur, o.name), r.Name)
			}
			switch {
			case c == nil:
				create = append(create, r.Def)
			case c.Def != r.Def:
				create = append(create, strings.Replace(r.Def, "CREATE RULE", "CREATE OR REPLACE RULE", 1))
			}
		}
	}
	return drop, create
}

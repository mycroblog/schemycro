// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"

	"github.com/mycroblog/schemycro"
)

// inspectPolicies reads the row-level security of the schema's tables and their policies into
// s, with the tables, views and columns the policies read.
func inspectPolicies(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` AND c.relkind IN ('r', 'p') ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		var table string
		var enabled, forced bool
		if err := rows.Scan(&table, &enabled, &forced); err != nil {
			return err
		}
		if t := s.Table(table); t != nil {
			t.RowSecurity, t.ForceRowSecurity = enabled, forced
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = scan(ctx, q, `
SELECT c.relname, pol.polname,
       CASE pol.polcmd WHEN 'r' THEN 'SELECT' WHEN 'a' THEN 'INSERT' WHEN 'w' THEN 'UPDATE'
         WHEN 'd' THEN 'DELETE' ELSE 'ALL' END,
       pol.polpermissive,
       (SELECT string_agg(r.name, ', ' ORDER BY r.name) FROM (
          SELECT CASE o WHEN 0 THEN 'PUBLIC' ELSE quote_ident(pg_get_userbyid(o)) END AS name
          FROM unnest(pol.polroles) o) r),
       COALESCE(pg_get_expr(pol.polqual, pol.polrelid), ''),
       COALESCE(pg_get_expr(pol.polwithcheck, pol.polrelid), '')
FROM pg_policy pol JOIN pg_class c ON c.oid = pol.polrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND `+own("c")+` ORDER BY 1, 2`, s.Name, func(rows *sql.Rows) error {
		var table string
		pol := &schemycro.Policy{}
		if err := rows.Scan(&table, &pol.Name, &pol.Command, &pol.Permissive, &pol.Roles, &pol.Using, &pol.Check); err != nil {
			return err
		}
		pol.Def = policyDef(table, pol)
		if t := s.Table(table); t != nil {
			t.Policies = append(t.Policies, pol)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT DISTINCT c.relname, pol.polname, r.relname, COALESCE(a.attname, '')
FROM pg_policy pol
JOIN pg_class c ON c.oid = pol.polrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_depend d ON d.classid = 'pg_policy'::regclass AND d.objid = pol.oid AND d.refclassid = 'pg_class'::regclass
JOIN pg_class r ON r.oid = d.refobjid AND r.relnamespace = n.oid
LEFT JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum = d.refobjsubid AND d.refobjsubid > 0
WHERE n.nspname = $1 ORDER BY 1, 2, 3, 4`, s.Name, func(rows *sql.Rows) error {
		var table, name string
		var u schemycro.Use
		if err := rows.Scan(&table, &name, &u.Relation, &u.Column); err != nil {
			return err
		}
		if t := s.Table(table); t != nil {
			if pol := findPolicy(t.Policies, name); pol != nil {
				pol.Uses = append(pol.Uses, u)
			}
		}
		return nil
	})
}

// policyDef writes the CREATE POLICY statement that creates pol on table.
func policyDef(table string, pol *schemycro.Policy) string {
	def := "CREATE POLICY " + quoteIdent(pol.Name) + " ON " + quoteIdent(table) + " AS "
	if pol.Permissive {
		def += "PERMISSIVE"
	} else {
		def += "RESTRICTIVE"
	}
	return def + " FOR " + pol.Command + " TO " + pol.Roles + policyClauses(pol)
}

// policyClauses writes the USING and WITH CHECK clauses of pol.
func policyClauses(pol *schemycro.Policy) string {
	var out string
	if pol.Using != "" {
		out += " USING (" + pol.Using + ")"
	}
	if pol.Check != "" {
		out += " WITH CHECK (" + pol.Check + ")"
	}
	return out
}

func findPolicy(ps []*schemycro.Policy, name string) *schemycro.Policy {
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// decidePolicies fills p.gonePolicies: the policies that go, whose table goes, that ALTER POLICY
// cannot change into the desired one (it changes neither the command nor the kind, and keeps a
// clause it is not given), that read what reads reports the plan drops or changes, or that call a
// function the plan drops.
func (p *planner) decidePolicies(droppedTable map[string]bool, reads func([]schemycro.Use) bool) {
	p.gonePolicies = map[string]bool{}
	for _, ct := range p.cur.Tables {
		dt := p.des.Table(ct.Name)
		for _, c := range ct.Policies {
			var d *schemycro.Policy
			if dt != nil {
				d = findPolicy(dt.Policies, c.Name)
			}
			if droppedTable[ct.Name] || d == nil || c.Def != d.Def && !alterable(c, d) ||
				reads(c.Uses) || p.calls(c.DependsOn, p.goneFns) {
				p.gonePolicies[triggerKey(ct.Name, c.Name)] = true
			}
		}
	}
}

// alterable reports whether ALTER POLICY changes from into to.
func alterable(from, to *schemycro.Policy) bool {
	return from.Command == to.Command && from.Permissive == to.Permissive &&
		(from.Using == "" || to.Using != "") && (from.Check == "" || to.Check != "")
}

// policies returns the statements that drop the policies decidePolicies decided to drop, which
// run first, and those that create or alter policies, which run last.
func (p *planner) policies() (drop, create []string) {
	for _, ct := range p.cur.Tables {
		for _, c := range ct.Policies {
			if p.gonePolicies[triggerKey(ct.Name, c.Name)] {
				drop = append(drop, "DROP POLICY "+quoteIdent(c.Name)+" ON "+quoteIdent(ct.Name))
			}
		}
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		for _, d := range dt.Policies {
			var c *schemycro.Policy
			if ct != nil && !p.gonePolicies[triggerKey(ct.Name, d.Name)] {
				c = findPolicy(ct.Policies, d.Name)
			}
			switch {
			case c == nil:
				create = append(create, d.Def)
			case c.Def != d.Def:
				create = append(create, "ALTER POLICY "+quoteIdent(d.Name)+" ON "+quoteIdent(dt.Name)+
					" TO "+d.Roles+policyClauses(d))
			}
		}
	}
	return drop, create
}

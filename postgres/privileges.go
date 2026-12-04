// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectPrivileges reads the owners of the objects of s that can have privileges, the
// privileges their owners grant on them, and their default ones.
func inspectPrivileges(ctx context.Context, q querier, s *schemycro.Schema) error {
	byKey := map[string]granted{}
	for _, c := range commentables(s, nil) {
		if c.privileges != nil {
			byKey[c.key] = c.granted
		}
	}
	// entries writes the privileges of acl that owner grants, one per line.
	entries := func(acl string) string {
		return `COALESCE((SELECT string_agg(entry, E'\n' ORDER BY entry COLLATE "C") FROM (
    SELECT CASE WHEN e.grantee = 0 THEN 'PUBLIC' WHEN e.grantee = x.owner THEN 'OWNER'
             ELSE quote_ident(pg_get_userbyid(e.grantee)) END || ' ' || e.privilege_type ||
           CASE WHEN e.is_grantable THEN ' WITH GRANT OPTION' ELSE '' END AS entry
    FROM aclexplode(` + acl + `) e WHERE e.grantor = x.owner) entries), '')`
	}
	return scan(ctx, q, `
WITH ns AS (SELECT oid FROM pg_namespace WHERE nspname = $1), x AS (
  SELECT CASE c.relkind WHEN 'r' THEN 'table ' WHEN 'p' THEN 'table ' WHEN 'v' THEN 'view ' WHEN 'm' THEN 'materialized view '
           ELSE 'sequence ' END || c.relname || CASE c.relkind WHEN 'S' THEN '()' ELSE '' END AS key,
         c.relacl AS acl, c.relowner AS owner, CASE c.relkind WHEN 'S' THEN 's' ELSE 'r' END::"char" AS kind
  FROM pg_class c WHERE c.relnamespace IN (SELECT oid FROM ns) AND c.relkind IN ('r', 'p', 'v', 'm', 'S')
  UNION ALL
  SELECT 'column ' || c.relname || '.' || a.attname, a.attacl, c.relowner, NULL
  FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
  WHERE c.relnamespace IN (SELECT oid FROM ns) AND c.relkind IN ('r', 'p', 'v', 'm')
  UNION ALL
  SELECT p.proname || '(' || oidvectortypes(p.proargtypes) || ')', p.proacl, p.proowner, 'f'
  FROM pg_proc p WHERE p.pronamespace IN (SELECT oid FROM ns)
  UNION ALL
  SELECT CASE t.typtype WHEN 'd' THEN 'domain ' WHEN 'c' THEN 'type ' WHEN 'e' THEN 'enum ' WHEN 'r' THEN 'range ' ELSE 'base type ' END || t.typname || '()',
         t.typacl, t.typowner, 'T'
  FROM pg_type t WHERE t.typnamespace IN (SELECT oid FROM ns) AND t.typtype IN ('d', 'c', 'r', 'e', 'b', 'p'))
SELECT x.key, quote_ident(pg_get_userbyid(x.owner)), x.acl IS NULL, `+entries("x.acl")+`,
       `+entries("acldefault(x.kind, x.owner)")+`
FROM x ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		var key, owner, acl, defaults string
		var none bool
		if err := rows.Scan(&key, &owner, &none, &acl, &defaults); err != nil {
			return err
		}
		g, ok := byKey[key]
		if !ok {
			return nil
		}
		if none {
			acl = defaults
		}
		*g.privileges = lines(acl)
		if g.column == "" {
			*g.owner, *g.defaults = owner, lines(defaults)
		}
		return nil
	})
}

// privilege splits an entry of a list of privileges (see schemycro.Table.Privileges) into its
// grantee, its privilege, and whether it comes with the grant option.
func privilege(entry string) (grantee, privilege string, option bool) {
	end := strings.IndexByte(entry, ' ')
	if strings.HasPrefix(entry, `"`) {
		// A quoted grantee ends at the quote that is not doubled.
		for i := 1; i < len(entry); i++ {
			if entry[i] == '"' {
				if i+1 < len(entry) && entry[i+1] == '"' {
					i++
					continue
				}
				end = i + 1
				break
			}
		}
	}
	grantee, rest := entry[:end], entry[end+1:]
	privilege, option = strings.CutSuffix(rest, " WITH GRANT OPTION")
	return grantee, privilege, option
}

// privileges returns the REVOKE and GRANT statements that bring the privileges of the objects of
// cur to those of des, given the statements before them: those that revoke what it should no
// longer have, then those that grant what it should have. The privileges of an object that
// comes, or that stmts drop and create again, start from its defaults, and it is owned by the
// role that runs the plan unless the plan gives it back its owner (a view or a function).
func privileges(cur, des *schemycro.Schema, drops map[string]string, stmts []string) []string {
	current := map[string]commentable{}
	for _, c := range commentables(cur, drops) {
		current[c.key] = c
	}
	var out []string
	for _, d := range commentables(des, drops) {
		if d.privileges == nil {
			continue
		}
		var from []string
		if d.defaults != nil {
			from = *d.defaults
		}
		owner := "CURRENT_USER"
		c, ok := current[d.key]
		switch kept := ok && !c.dropped(stmts); {
		case kept:
			from, owner = *c.privileges, *c.owner
		case ok && c.restored:
			owner = *c.owner
		}
		out = append(out, grantDelta(d.granted, from, *d.privileges, owner)...)
	}
	return out
}

// grantDelta returns the statements that change the privileges of the object of g from from to
// to, OWNER standing for owner: REVOKE for those that go, REVOKE GRANT OPTION FOR for those that
// lose it, and GRANT for those that come or gain it, one for each grantee and grant option.
func grantDelta(g granted, from, to []string, owner string) []string {
	type key struct{ grantee, privilege string }
	parse := func(entries []string) (map[key]bool, []key) {
		m := map[key]bool{}
		var keys []key
		for _, e := range entries {
			grantee, p, option := privilege(e)
			if grantee == "OWNER" {
				grantee = owner
			}
			k := key{grantee, p}
			m[k] = option
			keys = append(keys, k)
		}
		return m, keys
	}
	cur, curKeys := parse(from)
	des, desKeys := parse(to)
	on := " ON " + g.grant + " "
	// group writes one statement for each grantee, and grant option, in the order they come.
	type group struct {
		grantee string
		option  bool
	}
	write := func(keys []key, want func(key) (bool, bool), stmt func(group, string) string) []string {
		var order []group
		privileges := map[group][]string{}
		for _, k := range keys {
			option, ok := want(k)
			if !ok {
				continue
			}
			gr := group{k.grantee, option}
			if _, seen := privileges[gr]; !seen {
				order = append(order, gr)
			}
			p := k.privilege
			if g.column != "" {
				p += " (" + g.column + ")"
			}
			privileges[gr] = append(privileges[gr], p)
		}
		var out []string
		for _, gr := range order {
			out = append(out, stmt(gr, strings.Join(privileges[gr], ", ")))
		}
		return out
	}
	revoke := write(curKeys, func(k key) (bool, bool) {
		_, kept := des[k]
		return false, !kept
	}, func(gr group, p string) string { return "REVOKE " + p + on + "FROM " + gr.grantee })
	revoke = append(revoke, write(curKeys, func(k key) (bool, bool) {
		option, kept := des[k]
		return false, kept && cur[k] && !option
	}, func(gr group, p string) string { return "REVOKE GRANT OPTION FOR " + p + on + "FROM " + gr.grantee })...)
	grant := write(desKeys, func(k key) (bool, bool) {
		option, had := cur[k]
		return des[k], !had || des[k] && !option
	}, func(gr group, p string) string {
		stmt := "GRANT " + p + on + "TO " + gr.grantee
		if gr.option {
			stmt += " WITH GRANT OPTION"
		}
		return stmt
	})
	return slices.Concat(revoke, grant)
}

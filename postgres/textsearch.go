// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectTextSearch reads the text search dictionaries and configurations the schema creates
// into s. A template, parser or dictionary of pg_catalog or of the schema is named bare, others
// qualified.
func inspectTextSearch(ctx context.Context, q querier, s *schemycro.Schema) error {
	err := scan(ctx, q, `
SELECT d.dictname,
       CASE WHEN tn.nspname IN ('pg_catalog', $1) THEN quote_ident(t.tmplname)
         ELSE quote_ident(tn.nspname) || '.' || quote_ident(t.tmplname) END,
       COALESCE(d.dictinitoption, '')
FROM pg_ts_dict d JOIN pg_namespace n ON n.oid = d.dictnamespace
JOIN pg_ts_template t ON t.oid = d.dicttemplate JOIN pg_namespace tn ON tn.oid = t.tmplnamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_dict'::regclass AND x.objid = d.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		d := &schemycro.TextSearchDictionary{}
		if err := rows.Scan(&d.Name, &d.Template, &d.Options); err != nil {
			return err
		}
		d.Def = "CREATE TEXT SEARCH DICTIONARY " + quoteIdent(d.Name) + " (TEMPLATE = " + d.Template
		if d.Options != "" {
			d.Def += ", " + d.Options
		}
		d.Def += ")"
		s.TextSearchDictionaries = append(s.TextSearchDictionaries, d)
		return nil
	})
	if err != nil {
		return err
	}
	return scan(ctx, q, `
SELECT c.cfgname,
       CASE WHEN pn.nspname IN ('pg_catalog', $1) THEN quote_ident(p.prsname)
         ELSE quote_ident(pn.nspname) || '.' || quote_ident(p.prsname) END,
       COALESCE((
         SELECT string_agg(m.alias || ' WITH ' || m.dicts, E'\n' ORDER BY m.tokid) FROM (
           SELECT t.tokid, t.alias, string_agg(
                    CASE WHEN dn.nspname IN ('pg_catalog', $1) THEN quote_ident(d.dictname)
                      ELSE quote_ident(dn.nspname) || '.' || quote_ident(d.dictname) END,
                    ', ' ORDER BY cm.mapseqno) AS dicts
           FROM pg_ts_config_map cm
           JOIN ts_token_type(c.cfgparser) t ON t.tokid = cm.maptokentype
           JOIN pg_ts_dict d ON d.oid = cm.mapdict JOIN pg_namespace dn ON dn.oid = d.dictnamespace
           WHERE cm.mapcfg = c.oid GROUP BY t.tokid, t.alias) m), ''),
       COALESCE((
         SELECT string_agg(DISTINCT 'text search dictionary ' || d.dictname || '()', E'\n')
         FROM pg_ts_config_map cm JOIN pg_ts_dict d ON d.oid = cm.mapdict
         WHERE cm.mapcfg = c.oid AND d.dictnamespace = n.oid), '')
FROM pg_ts_config c JOIN pg_namespace n ON n.oid = c.cfgnamespace
JOIN pg_ts_parser p ON p.oid = c.cfgparser JOIN pg_namespace pn ON pn.oid = p.prsnamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_ts_config'::regclass AND x.objid = c.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		c := &schemycro.TextSearchConfiguration{}
		var mappings, dicts string
		if err := rows.Scan(&c.Name, &c.Parser, &mappings, &dicts); err != nil {
			return err
		}
		c.Def = "CREATE TEXT SEARCH CONFIGURATION " + quoteIdent(c.Name) + " (PARSER = " + c.Parser + ")"
		for _, m := range lines(mappings) {
			c.Mappings = append(c.Mappings, "ALTER TEXT SEARCH CONFIGURATION "+quoteIdent(c.Name)+" ADD MAPPING FOR "+m)
		}
		c.Functions = lines(dicts)
		s.TextSearchConfigurations = append(s.TextSearchConfigurations, c)
		return nil
	})
}

// alterTextSearch returns the statements that change the dictionary or the configuration of
// cur that changes, by signature, into that of des, where ALTER can: a dictionary that keeps its
// template, and a configuration that keeps its parser.
func alterTextSearch(cur, des *schemycro.Schema) map[string][]string {
	out := map[string][]string{}
	for _, c := range cur.TextSearchDictionaries {
		for _, d := range des.TextSearchDictionaries {
			if c.Name != d.Name || c.Template != d.Template || c.Options == d.Options {
				continue
			}
			options := splitOptions(d.Options)
			keep := map[string]bool{}
			for _, o := range options {
				name, _, _ := strings.Cut(o, " = ")
				keep[name] = true
			}
			// An option given without a value is removed.
			for _, o := range splitOptions(c.Options) {
				if name, _, _ := strings.Cut(o, " = "); !keep[name] {
					options = append(options, name)
				}
			}
			out[d.Signature()] = []string{"ALTER TEXT SEARCH DICTIONARY " + quoteIdent(d.Name) + " (" + strings.Join(options, ", ") + ")"}
		}
	}
	for _, c := range cur.TextSearchConfigurations {
		for _, d := range des.TextSearchConfigurations {
			if c.Name != d.Name || c.Parser != d.Parser {
				continue
			}
			var stmts []string
			if len(c.Mappings) > 0 {
				var tokens []string
				for _, m := range c.Mappings {
					token, _, _ := strings.Cut(strings.TrimPrefix(m, "ALTER TEXT SEARCH CONFIGURATION "+quoteIdent(c.Name)+" ADD MAPPING FOR "), " WITH ")
					tokens = append(tokens, token)
				}
				stmts = append(stmts, "ALTER TEXT SEARCH CONFIGURATION "+quoteIdent(c.Name)+" DROP MAPPING FOR "+strings.Join(tokens, ", "))
			}
			out[d.Signature()] = append(stmts, d.Mappings...)
		}
	}
	return out
}

// splitOptions splits the options of a dictionary as PostgreSQL stores them, whose values are
// quoted, at the commas between them.
func splitOptions(s string) []string {
	var out []string
	start, quoted := 0, false
	for i, r := range s {
		switch {
		case r == '\'':
			quoted = !quoted
		case r == ',' && !quoted:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	if rest := strings.TrimSpace(s[start:]); rest != "" {
		out = append(out, rest)
	}
	return out
}

// inspectConversions reads the conversions the schema creates into s. A function of pg_catalog
// or of the schema is named bare, others qualified.
func inspectConversions(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT c.conname, c.condefault, pg_encoding_to_char(c.conforencoding), pg_encoding_to_char(c.contoencoding),
       CASE WHEN pn.nspname IN ('pg_catalog', $1) THEN quote_ident(p.proname)
         ELSE quote_ident(pn.nspname) || '.' || quote_ident(p.proname) END,
       CASE WHEN pn.nspname = $1 THEN p.proname || '(' || oidvectortypes(p.proargtypes) || ')' ELSE '' END
FROM pg_conversion c JOIN pg_namespace n ON n.oid = c.connamespace
JOIN pg_proc p ON p.oid = c.conproc JOIN pg_namespace pn ON pn.oid = p.pronamespace
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_conversion'::regclass AND x.objid = c.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		c := &schemycro.Conversion{}
		var isDefault bool
		var from, to, fn, sig string
		if err := rows.Scan(&c.Name, &isDefault, &from, &to, &fn, &sig); err != nil {
			return err
		}
		c.Def = "CREATE "
		if isDefault {
			c.Def += "DEFAULT "
		}
		c.Def += "CONVERSION " + quoteIdent(c.Name) + " FOR " + quoteLiteral(from) + " TO " + quoteLiteral(to) + " FROM " + fn
		if sig != "" {
			c.Functions = []string{sig}
		}
		s.Conversions = append(s.Conversions, c)
		return nil
	})
}

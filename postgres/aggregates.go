// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectAggregates gives the aggregates among the functions of s their definitions, built from
// pg_aggregate, and adds their kind to their result: CREATE OR REPLACE AGGREGATE cannot change
// either, nor turn a function into an aggregate.
func inspectAggregates(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT p.proname || '(' || oidvectortypes(p.proargtypes) || ')', a.aggkind::text,
       a.aggtransfn::regproc::text, format_type(a.aggtranstype, NULL), a.aggtransspace,
       CASE WHEN a.aggfinalfn = 0 THEN '' ELSE a.aggfinalfn::regproc::text END, a.aggfinalextra,
       a.aggfinalmodify::text,
       CASE WHEN a.aggcombinefn = 0 THEN '' ELSE a.aggcombinefn::regproc::text END,
       CASE WHEN a.aggserialfn = 0 THEN '' ELSE a.aggserialfn::regproc::text END,
       CASE WHEN a.aggdeserialfn = 0 THEN '' ELSE a.aggdeserialfn::regproc::text END,
       a.agginitval IS NOT NULL, COALESCE(a.agginitval, ''),
       CASE WHEN a.aggmtransfn = 0 THEN '' ELSE a.aggmtransfn::regproc::text END,
       CASE WHEN a.aggminvtransfn = 0 THEN '' ELSE a.aggminvtransfn::regproc::text END,
       CASE WHEN a.aggmtranstype = 0 THEN '' ELSE format_type(a.aggmtranstype, NULL) END, a.aggmtransspace,
       CASE WHEN a.aggmfinalfn = 0 THEN '' ELSE a.aggmfinalfn::regproc::text END, a.aggmfinalextra,
       a.aggmfinalmodify::text, a.aggminitval IS NOT NULL, COALESCE(a.aggminitval, ''),
       COALESCE((SELECT o.oprname::text FROM pg_operator o WHERE o.oid = a.aggsortop), ''), p.proparallel::text
FROM pg_aggregate a JOIN pg_proc p ON p.oid = a.aggfnoid JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1`, s.Name, func(rows *sql.Rows) error {
		var sig, kind, sfunc, stype, final, modify, combine, serial, deserial, init string
		var msfunc, minvfunc, mstype, mfinal, mmodify, minit, sortop, parallel string
		var sspace, msspace int
		var finalExtra, hasInit, mfinalExtra, hasMinit bool
		if err := rows.Scan(&sig, &kind, &sfunc, &stype, &sspace, &final, &finalExtra, &modify, &combine, &serial,
			&deserial, &hasInit, &init, &msfunc, &minvfunc, &mstype, &msspace, &mfinal, &mfinalExtra, &mmodify,
			&hasMinit, &minit, &sortop, &parallel); err != nil {
			return err
		}
		f := s.Function(sig)
		if f == nil {
			return nil
		}
		modes := map[string]string{"r": "READ_ONLY", "s": "SHAREABLE", "w": "READ_WRITE"}
		opts := []string{"SFUNC = " + sfunc, "STYPE = " + stype}
		set := func(name, value string) {
			if value != "" {
				opts = append(opts, name+" = "+value)
			}
		}
		if sspace != 0 {
			set("SSPACE", strconv.Itoa(sspace))
		}
		set("FINALFUNC", final)
		if finalExtra {
			opts = append(opts, "FINALFUNC_EXTRA")
		}
		set("FINALFUNC_MODIFY", modes[modify])
		set("COMBINEFUNC", combine)
		set("SERIALFUNC", serial)
		set("DESERIALFUNC", deserial)
		if hasInit {
			set("INITCOND", quoteLiteral(init))
		}
		if msfunc != "" {
			set("MSFUNC", msfunc)
			set("MINVFUNC", minvfunc)
			set("MSTYPE", mstype)
			if msspace != 0 {
				set("MSSPACE", strconv.Itoa(msspace))
			}
			set("MFINALFUNC", mfinal)
			if mfinalExtra {
				opts = append(opts, "MFINALFUNC_EXTRA")
			}
			set("MFINALFUNC_MODIFY", modes[mmodify])
			if hasMinit {
				set("MINITCOND", quoteLiteral(minit))
			}
		}
		set("SORTOP", sortop)
		set("PARALLEL", map[string]string{"s": "SAFE", "r": "RESTRICTED"}[parallel])
		if kind == "h" {
			opts = append(opts, "HYPOTHETICAL")
		}
		params := f.Params
		if params == "" {
			params = "*"
		}
		f.Def = "CREATE OR REPLACE AGGREGATE " + quoteIdent(f.Name) + "(" + params + ") (" + strings.Join(opts, ", ") + ")"
		f.Kind = map[string]string{"n": "aggregate", "o": "ordered-set aggregate", "h": "hypothetical-set aggregate"}[kind]
		return nil
	})
}

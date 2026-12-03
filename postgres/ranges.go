// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"

	"github.com/mycroblog/schemycro"
)

// inspectRanges reads the range types the schema creates into s. Those with a canonical function
// are refused by unsupported.
func inspectRanges(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT t.typname, format_type(r.rngsubtype, NULL), CASE WHEN oc.opcdefault THEN '' ELSE oc.opcname END,
       CASE WHEN r.rngcollation <> 0 AND r.rngcollation <> st.typcollation THEN co.collname ELSE '' END,
       CASE WHEN r.rngsubdiff = 0 THEN '' ELSE r.rngsubdiff::regproc::text END, m.typname
FROM pg_range r JOIN pg_type t ON t.oid = r.rngtypid JOIN pg_namespace n ON n.oid = t.typnamespace
JOIN pg_type st ON st.oid = r.rngsubtype JOIN pg_opclass oc ON oc.oid = r.rngsubopc
JOIN pg_type m ON m.oid = r.rngmultitypid LEFT JOIN pg_collation co ON co.oid = r.rngcollation
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		r := &schemycro.RangeType{}
		if err := rows.Scan(&r.Name, &r.Subtype, &r.OperatorClass, &r.Collation, &r.SubtypeDiff, &r.Multirange); err != nil {
			return err
		}
		r.Def = "CREATE TYPE " + quoteIdent(r.Name) + " AS RANGE (SUBTYPE = " + r.Subtype
		if r.OperatorClass != "" {
			r.Def += ", SUBTYPE_OPCLASS = " + quoteIdent(r.OperatorClass)
		}
		if r.Collation != "" {
			r.Def += ", COLLATION = " + quoteIdent(r.Collation)
		}
		if r.SubtypeDiff != "" {
			r.Def += ", SUBTYPE_DIFF = " + r.SubtypeDiff
		}
		r.Def += ", MULTIRANGE_TYPE_NAME = " + quoteIdent(r.Multirange) + ")"
		s.Ranges = append(s.Ranges, r)
		return nil
	})
}

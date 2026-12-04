// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectRanges reads the range types the schema creates into s, with their canonical functions.
func inspectRanges(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT t.typname, format_type(r.rngsubtype, NULL), CASE WHEN oc.opcdefault THEN '' ELSE oc.opcname END,
       CASE WHEN r.rngcollation <> 0 AND r.rngcollation <> st.typcollation THEN co.collname ELSE '' END,
       CASE WHEN r.rngsubdiff = 0 THEN '' ELSE r.rngsubdiff::regproc::text END, m.typname,
       COALESCE(cp.proname, ''), COALESCE(oidvectortypes(cp.proargtypes), ''), quote_ident(n.nspname),
       COALESCE(pg_get_functiondef(cp.oid), ''), COALESCE(pg_get_function_result(cp.oid), ''),
       COALESCE(pg_get_function_arguments(cp.oid), '')
FROM pg_range r JOIN pg_type t ON t.oid = r.rngtypid JOIN pg_namespace n ON n.oid = t.typnamespace
JOIN pg_type st ON st.oid = r.rngsubtype JOIN pg_opclass oc ON oc.oid = r.rngsubopc
JOIN pg_type m ON m.oid = r.rngmultitypid LEFT JOIN pg_collation co ON co.oid = r.rngcollation
LEFT JOIN pg_proc cp ON cp.oid = r.rngcanonical
WHERE n.nspname = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_type'::regclass AND x.objid = t.oid AND x.deptype = 'e')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		r := &schemycro.RangeType{}
		f := &schemycro.Function{}
		var qualifier string
		if err := rows.Scan(&r.Name, &r.Subtype, &r.OperatorClass, &r.Collation, &r.SubtypeDiff, &r.Multirange,
			&f.Name, &f.Args, &qualifier, &f.Def, &f.Returns, &f.Params); err != nil {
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
		if f.Name != "" {
			// pg_get_functiondef qualifies the name whatever the search path.
			f.Def = strings.Replace(strings.TrimSpace(f.Def), " "+qualifier+".", " ", 1)
			r.Canonical = f
			r.Def += ", CANONICAL = " + quoteIdent(f.Name)
		}
		r.Def += ", MULTIRANGE_TYPE_NAME = " + quoteIdent(r.Multirange) + ")"
		s.Ranges = append(s.Ranges, r)
		return nil
	})
}

// dropType returns the statement that drops the type name with CASCADE, which takes with it
// the functions that it and they depend on each other through, such as the canonical function
// of a range type: PostgreSQL drops neither of them alone. It raises an error instead when any
// other object depends on the type, its multirange type, the array types and functions
// PostgreSQL creates with them, or those functions.
func dropType(name string) string {
	typ := quoteLiteral(quoteIdent(name)) + "::regtype"
	return `DO $schemycro$
BEGIN
  IF EXISTS (
    WITH types(oid) AS (
      SELECT t.oid FROM pg_type t
      WHERE t.oid = ` + typ + `
        OR t.oid IN (SELECT r.rngmultitypid FROM pg_range r WHERE r.rngtypid = ` + typ + `)),
    own(classid, oid) AS (
      SELECT 'pg_type'::regclass::oid, oid FROM types
      UNION ALL
      SELECT d.classid, d.objid FROM pg_depend d
      WHERE d.deptype = 'i' AND d.refclassid = 'pg_type'::regclass AND d.refobjid IN (SELECT oid FROM types)
      UNION ALL
      SELECT 'pg_proc'::regclass::oid, d.refobjid FROM pg_depend d
      WHERE d.classid = 'pg_type'::regclass AND d.objid = ` + typ + ` AND d.refclassid = 'pg_proc'::regclass
        AND EXISTS (SELECT 1 FROM pg_depend b WHERE b.classid = 'pg_proc'::regclass AND b.objid = d.refobjid
          AND b.refclassid = 'pg_type'::regclass AND b.refobjid IN (SELECT oid FROM types)))
    SELECT 1 FROM pg_depend d JOIN own o ON o.classid = d.refclassid AND o.oid = d.refobjid
    WHERE d.deptype = 'n' AND NOT EXISTS (SELECT 1 FROM own x WHERE x.classid = d.classid AND x.oid = d.objid))
  THEN
    RAISE EXCEPTION 'schemycro: other objects depend on type %', ` + quoteLiteral(name) + `;
  END IF;
  DROP TYPE ` + quoteIdent(name) + ` CASCADE;
END
$schemycro$`
}

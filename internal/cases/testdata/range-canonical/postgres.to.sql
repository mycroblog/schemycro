-- SPDX-License-Identifier: MIT
-- ir gains a difference function: it is dropped with its canonical function and created again,
-- with i and ia cast to text and back, and t_i and v, which calls the canonical function, dropped
-- and created around it. Only the canonical function of cr changes: cr is created again too, and
-- its canonical function gets its comment and privileges back. The
-- comment of ir_canon changes and PUBLIC loses EXECUTE on it. gr goes with its column; nr comes,
-- with a column of it. lr loses its canonical function, which goes with it.
CREATE TYPE ir;
CREATE FUNCTION ir_canon(ir) RETURNS ir LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
CREATE TYPE ir AS RANGE (SUBTYPE = integer, CANONICAL = ir_canon, SUBTYPE_DIFF = int4range_subdiff);
CREATE TYPE cr;
CREATE FUNCTION cr_canon(cr) RETURNS cr LANGUAGE internal IMMUTABLE STRICT COST 2 AS 'int4range_canonical';
CREATE TYPE cr AS RANGE (SUBTYPE = integer, CANONICAL = cr_canon);
CREATE TYPE nr;
CREATE FUNCTION nr_canon(nr) RETURNS nr LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
CREATE TYPE nr AS RANGE (SUBTYPE = integer, CANONICAL = nr_canon);
CREATE TABLE t (id integer PRIMARY KEY, i ir, ia ir[], c cr, n nr);
CREATE INDEX t_i ON t USING gist (i);
CREATE VIEW v AS SELECT id, ir_canon(i) AS ci, c FROM t;
COMMENT ON FUNCTION ir_canon(ir) IS 'canonical';
REVOKE EXECUTE ON FUNCTION ir_canon(ir) FROM PUBLIC;
COMMENT ON FUNCTION cr_canon(cr) IS 'kept';
REVOKE EXECUTE ON FUNCTION cr_canon(cr) FROM PUBLIC;
CREATE TYPE lr AS RANGE (SUBTYPE = integer);
CREATE TABLE tl (r lr);

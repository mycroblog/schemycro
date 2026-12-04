-- SPDX-License-Identifier: MIT
CREATE TYPE ir;
CREATE FUNCTION ir_canon(ir) RETURNS ir LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
CREATE TYPE ir AS RANGE (SUBTYPE = integer, CANONICAL = ir_canon);
CREATE TYPE cr;
CREATE FUNCTION cr_canon(cr) RETURNS cr LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
CREATE TYPE cr AS RANGE (SUBTYPE = integer, CANONICAL = cr_canon);
CREATE TYPE gr;
CREATE FUNCTION gr_canon(gr) RETURNS gr LANGUAGE internal IMMUTABLE STRICT AS 'int4range_canonical';
CREATE TYPE gr AS RANGE (SUBTYPE = integer, CANONICAL = gr_canon);
CREATE TABLE t (id integer PRIMARY KEY, i ir, ia ir[], c cr, g gr);
CREATE INDEX t_i ON t USING gist (i);
CREATE VIEW v AS SELECT id, ir_canon(i) AS ci, c FROM t;
COMMENT ON FUNCTION ir_canon(ir) IS 'canon';
COMMENT ON FUNCTION cr_canon(cr) IS 'kept';
REVOKE EXECUTE ON FUNCTION cr_canon(cr) FROM PUBLIC;

-- SPDX-License-Identifier: MIT
-- Every comment changes or goes, or comes on an object without one, but for those on objects the
-- plan creates again: v renames a column and m changes its query, so both are dropped and
-- created again with their columns, indexes, rules and triggers, and f changes its return type; they keep
-- their comments. t.b gains one, t.a loses its own.
CREATE TABLE t (id integer PRIMARY KEY, a text, b integer, CONSTRAINT t_b CHECK (b > 0));
CREATE INDEX t_a ON t (a);
CREATE VIEW v AS SELECT id, a AS label FROM t;
CREATE MATERIALIZED VIEW m AS SELECT id, a, b FROM t;
CREATE INDEX m_id ON m (id);
CREATE FUNCTION f(x integer) RETURNS bigint LANGUAGE sql AS 'SELECT x';
CREATE FUNCTION g() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
CREATE TRIGGER tg BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION g();
ALTER TABLE t ENABLE ROW LEVEL SECURITY;
CREATE POLICY p ON t USING (true);
CREATE RULE r AS ON DELETE TO v DO INSTEAD NOTHING;
CREATE FUNCTION vi() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
CREATE TRIGGER vt INSTEAD OF INSERT ON v FOR EACH ROW EXECUTE FUNCTION vi();
CREATE STATISTICS st (dependencies) ON a, b FROM t;
CREATE COLLATION co FROM "C";
CREATE FUNCTION eq3(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT a = b';
CREATE OPERATOR === (LEFTARG = integer, RIGHTARG = integer, FUNCTION = eq3);
CREATE OPERATOR FAMILY fam USING hash;
CREATE OPERATOR CLASS cls FOR TYPE integer USING btree AS OPERATOR 1 <, FUNCTION 1 btint4cmp(integer, integer);
CREATE TEXT SEARCH DICTIONARY dict (TEMPLATE = simple);
CREATE TEXT SEARCH CONFIGURATION cfg (PARSER = default);
CREATE DOMAIN pos AS integer CONSTRAINT pos_check CHECK (VALUE > 0);
CREATE TYPE pt AS (x integer, y integer);
CREATE TYPE span AS RANGE (SUBTYPE = integer);
CREATE SEQUENCE seq;
COMMENT ON TABLE t IS 'the table t';
COMMENT ON COLUMN t.b IS 'new b';
COMMENT ON CONSTRAINT t_b ON t IS 'b stays positive';
COMMENT ON INDEX t_a IS 'by a, it''s quoted';
COMMENT ON VIEW v IS 'the v';
COMMENT ON COLUMN v.id IS 'id of v';
COMMENT ON COLUMN v.label IS 'label of v';
COMMENT ON MATERIALIZED VIEW m IS 'the m';
COMMENT ON COLUMN m.a IS 'a of m';
COMMENT ON INDEX m_id IS 'by id';
COMMENT ON FUNCTION f(integer) IS 'the f';
COMMENT ON FUNCTION g() IS 'the g';
COMMENT ON TRIGGER tg ON t IS 'the trigger';
COMMENT ON POLICY p ON t IS 'the policy';
COMMENT ON RULE r ON v IS 'the r';
COMMENT ON TRIGGER vt ON v IS 'the vt';
COMMENT ON STATISTICS st IS 'the statistics';
COMMENT ON COLLATION co IS 'the collation';
COMMENT ON OPERATOR === (integer, integer) IS 'the operator';
COMMENT ON OPERATOR FAMILY fam USING hash IS 'the family';
COMMENT ON OPERATOR CLASS cls USING btree IS 'the class';
COMMENT ON TEXT SEARCH DICTIONARY dict IS 'the dictionary';
COMMENT ON TEXT SEARCH CONFIGURATION cfg IS 'the configuration';
COMMENT ON DOMAIN pos IS 'the domain';
COMMENT ON CONSTRAINT pos_check ON DOMAIN pos IS 'still positive';
COMMENT ON TYPE pt IS 'the type';
COMMENT ON COLUMN pt.y IS 'y of pt';
COMMENT ON TYPE span IS 'the range';
COMMENT ON SEQUENCE seq IS 'the sequence';

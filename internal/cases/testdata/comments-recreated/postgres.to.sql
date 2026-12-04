-- SPDX-License-Identifier: MIT
-- No comment changes, but the plan drops and creates again the objects that carry them: t.g
-- becomes generated, t_b and t_a change, tg fires after, p applies to all commands, st gains a kind,
-- co changes its locale, === its function, cls its strategies, dict its template, pos its base
-- type, so pair, of it, goes and comes, small its bound, and span its multirange name; bump
-- returns bigint, so rt, which calls it, goes and comes; qty_max changes in place.
CREATE TABLE t (id integer PRIMARY KEY, a text, b integer, g integer GENERATED ALWAYS AS (b + 1) STORED,
  CONSTRAINT t_b CHECK (b > 1));
CREATE INDEX t_a ON t (a DESC);
CREATE FUNCTION trg() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
CREATE TRIGGER tg AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION trg();
ALTER TABLE t ENABLE ROW LEVEL SECURITY;
CREATE POLICY p ON t USING (true);
CREATE STATISTICS st (dependencies, ndistinct) ON a, b FROM t;
CREATE COLLATION co (provider = libc, locale = 'POSIX');
CREATE FUNCTION eq3(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT a = b';
CREATE FUNCTION eq4(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT a = b';
CREATE OPERATOR === (LEFTARG = integer, RIGHTARG = integer, FUNCTION = eq4);
CREATE OPERATOR CLASS cls FOR TYPE integer USING btree AS OPERATOR 1 <, OPERATOR 5 >, FUNCTION 1 btint4cmp(integer, integer);
CREATE TEXT SEARCH DICTIONARY dict (TEMPLATE = snowball, LANGUAGE = english);
CREATE TEXT SEARCH CONFIGURATION cfg (PARSER = default);
CREATE DOMAIN pos AS bigint CONSTRAINT pos_check CHECK (VALUE > 0) CONSTRAINT small CHECK (VALUE < 50);
CREATE FUNCTION bump(x integer) RETURNS bigint LANGUAGE sql AS 'SELECT x';
CREATE RULE rt AS ON UPDATE TO t DO ALSO SELECT bump(1);
CREATE DOMAIN qty AS integer CONSTRAINT qty_max CHECK (VALUE < 20);
CREATE TYPE pair AS (a pos, b integer);
CREATE TYPE span AS RANGE (SUBTYPE = integer, MULTIRANGE_TYPE_NAME = spans);
COMMENT ON COLUMN t.g IS 'g of t';
COMMENT ON CONSTRAINT t_b ON t IS 'b is positive';
COMMENT ON INDEX t_a IS 'by a';
COMMENT ON TRIGGER tg ON t IS 'the tg';
COMMENT ON POLICY p ON t IS 'the p';
COMMENT ON STATISTICS st IS 'the st';
COMMENT ON COLLATION co IS 'the co';
COMMENT ON OPERATOR === (integer, integer) IS 'the ===';
COMMENT ON OPERATOR CLASS cls USING btree IS 'the cls';
COMMENT ON TEXT SEARCH DICTIONARY dict IS 'the dict';
COMMENT ON TEXT SEARCH CONFIGURATION cfg IS 'the cfg';
COMMENT ON DOMAIN pos IS 'the pos';
COMMENT ON CONSTRAINT pos_check ON DOMAIN pos IS 'positive';
COMMENT ON CONSTRAINT small ON DOMAIN pos IS 'small';
COMMENT ON TYPE span IS 'the span';
COMMENT ON RULE rt ON t IS 'the rt';
COMMENT ON CONSTRAINT qty_max ON DOMAIN qty IS 'at most';
COMMENT ON TYPE pair IS 'the pair';
COMMENT ON COLUMN pair.a IS 'a of pair';

-- SPDX-License-Identifier: MIT
-- span gains a difference function and a multirange name of its own, and words orders by "POSIX":
-- both are dropped and created again, with the columns cast to text and back, and t_s, t_w, v and
-- width dropped and created around them, and nonempty, a domain over span, with its column cast
-- to text. pat orders by text_pattern_ops. gone goes with its column; fresh comes, with a column
-- of it.
CREATE FUNCTION zdiff(a integer, b integer) RETURNS double precision LANGUAGE sql IMMUTABLE
  AS 'SELECT (a - b)::double precision';
CREATE TYPE span AS RANGE (SUBTYPE = integer, SUBTYPE_DIFF = zdiff, MULTIRANGE_TYPE_NAME = spans);
CREATE TYPE words AS RANGE (SUBTYPE = text, COLLATION = "POSIX");
CREATE TYPE fresh AS RANGE (SUBTYPE = numeric);
CREATE DOMAIN nonempty AS span CHECK (NOT isempty(VALUE));
CREATE TABLE t (id integer PRIMARY KEY, s span, ss span[], ne nonempty, m spans, w words, f fresh);
CREATE INDEX t_s ON t USING gist (s);
ALTER TABLE t ADD CONSTRAINT t_w EXCLUDE USING gist (w WITH &&);
CREATE VIEW v AS SELECT id, lower(s) AS lo FROM t;
CREATE FUNCTION width(r span) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT upper(r) - lower(r)';
CREATE TABLE g (id integer);
CREATE TYPE pat AS RANGE (SUBTYPE = text, SUBTYPE_OPCLASS = text_pattern_ops);
CREATE TABLE tp (r pat);

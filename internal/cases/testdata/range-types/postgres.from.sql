-- SPDX-License-Identifier: MIT
CREATE TYPE span AS RANGE (SUBTYPE = integer);
CREATE TYPE words AS RANGE (SUBTYPE = text, COLLATION = "C");
CREATE TYPE gone AS RANGE (SUBTYPE = date);
CREATE DOMAIN nonempty AS span CHECK (NOT isempty(VALUE));
CREATE TABLE t (id integer PRIMARY KEY, s span, ss span[], ne nonempty, m span_multirange, w words);
CREATE INDEX t_s ON t USING gist (s);
ALTER TABLE t ADD CONSTRAINT t_w EXCLUDE USING gist (w WITH &&);
CREATE VIEW v AS SELECT id, lower(s) AS lo FROM t;
CREATE FUNCTION width(r span) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT upper(r) - lower(r)';
CREATE TABLE g (d gone);
CREATE TYPE pat AS RANGE (SUBTYPE = text);
CREATE TABLE tp (r pat);

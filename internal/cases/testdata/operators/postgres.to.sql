-- SPDX-License-Identifier: MIT
-- ==== gets selectivity estimators, so it is dropped and created with abs_ops and old_ops, which
-- use it, and v, which reads it; ### goes; <<= and abs_le come, and abs_ops gets <<= as
-- strategy 2. abs_cmp renames its parameters, which CREATE OR REPLACE cannot do, so it is
-- dropped and created with abs_ops and the index t_a; so does abs_lt, with <<<, which calls it.
-- old_ops goes with its family, and new_ops comes with its own.
CREATE FUNCTION abs_lt(x integer, y integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(x) < abs(y)';
CREATE FUNCTION abs_le(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(a) <= abs(b)';
CREATE FUNCTION abs_eq(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(a) = abs(b)';
CREATE FUNCTION abs_cmp(x integer, y integer) RETURNS integer LANGUAGE sql IMMUTABLE
  AS 'SELECT sign(abs(x) - abs(y))::integer';
CREATE FUNCTION abs_hash(a integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT hashint4(abs(a))';
CREATE OPERATOR <<< (FUNCTION = abs_lt, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR <<= (FUNCTION = abs_le, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR ==== (FUNCTION = abs_eq, LEFTARG = integer, RIGHTARG = integer, RESTRICT = eqsel, JOIN = eqjoinsel);
CREATE OPERATOR CLASS abs_ops FOR TYPE integer USING btree AS
  OPERATOR 1 <<<, OPERATOR 2 <<=, OPERATOR 3 ====, FUNCTION 1 abs_cmp(integer, integer);
CREATE OPERATOR CLASS new_ops FOR TYPE integer USING hash AS OPERATOR 1 ====, FUNCTION 1 abs_hash(integer);
CREATE TABLE t (a integer);
CREATE INDEX t_a ON t (a abs_ops);
CREATE VIEW v AS SELECT a ==== 3 AS x FROM t;

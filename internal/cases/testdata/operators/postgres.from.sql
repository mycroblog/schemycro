-- SPDX-License-Identifier: MIT
CREATE FUNCTION abs_lt(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(a) < abs(b)';
CREATE FUNCTION abs_eq(a integer, b integer) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT abs(a) = abs(b)';
CREATE FUNCTION abs_cmp(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE
  AS 'SELECT sign(abs(a) - abs(b))::integer';
CREATE FUNCTION abs_hash(a integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT hashint4(abs(a))';
CREATE OPERATOR <<< (FUNCTION = abs_lt, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR ==== (FUNCTION = abs_eq, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR ### (FUNCTION = abs_eq, LEFTARG = integer, RIGHTARG = integer);
CREATE OPERATOR CLASS abs_ops FOR TYPE integer USING btree AS
  OPERATOR 1 <<<, OPERATOR 3 ====, FUNCTION 1 abs_cmp(integer, integer);
CREATE OPERATOR CLASS old_ops FOR TYPE integer USING hash AS OPERATOR 1 ====, FUNCTION 1 abs_hash(integer);
CREATE TABLE t (a integer);
CREATE INDEX t_a ON t (a abs_ops);
CREATE VIEW v AS SELECT a ==== 3 AS x FROM t;

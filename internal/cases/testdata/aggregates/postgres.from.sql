-- SPDX-License-Identifier: MIT
CREATE TABLE t (g integer, n integer, x double precision);
CREATE FUNCTION add2(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT a + b';
CREATE FUNCTION add_sq(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT a + b * b';
CREATE AGGREGATE total(integer) (SFUNC = add2, STYPE = integer, INITCOND = '0');
CREATE VIEW totals AS SELECT g, total(n) AS total FROM t GROUP BY g;
CREATE AGGREGATE widen(integer) (SFUNC = add2, STYPE = integer);
CREATE VIEW widened AS SELECT widen(n) AS w FROM t;
CREATE AGGREGATE gone(integer) (SFUNC = int4pl, STYPE = integer);
CREATE AGGREGATE pct(double precision ORDER BY double precision) (
  SFUNC = ordered_set_transition, STYPE = internal, FINALFUNC = percentile_disc_final, FINALFUNC_EXTRA);
CREATE FUNCTION became(integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT 1';

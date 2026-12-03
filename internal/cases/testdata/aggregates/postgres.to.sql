-- SPDX-License-Identifier: MIT
-- total's state function changes, in place under the view that calls it; widen comes to return
-- bigint, so it is dropped and created again with widened; gone goes; fresh, with moving-aggregate
-- functions, comes, and cnt, of no arguments; pct gains parallel safety; the function became
-- becomes an aggregate.
CREATE TABLE t (g integer, n integer, x double precision);
CREATE FUNCTION add2(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT a + b';
CREATE FUNCTION add_sq(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT a + b * b';
CREATE FUNCTION to_big(a integer) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT a::bigint';
CREATE AGGREGATE total(integer) (SFUNC = add_sq, STYPE = integer, INITCOND = '0');
CREATE VIEW totals AS SELECT g, total(n) AS total FROM t GROUP BY g;
CREATE AGGREGATE widen(integer) (SFUNC = add2, STYPE = integer, FINALFUNC = to_big);
CREATE VIEW widened AS SELECT widen(n) AS w FROM t;
CREATE AGGREGATE fresh(integer) (SFUNC = int4pl, STYPE = integer, MSFUNC = int4pl, MINVFUNC = int4mi,
  MSTYPE = integer, SORTOP = >);
CREATE AGGREGATE pct(double precision ORDER BY double precision) (
  SFUNC = ordered_set_transition, STYPE = internal, FINALFUNC = percentile_disc_final, FINALFUNC_EXTRA,
  PARALLEL = SAFE);
CREATE AGGREGATE became(integer) (SFUNC = int4pl, STYPE = integer);
CREATE AGGREGATE cnt(*) (SFUNC = int8inc, STYPE = bigint, INITCOND = '0');

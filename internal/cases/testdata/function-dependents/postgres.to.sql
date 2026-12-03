-- SPDX-License-Identifier: MIT
-- dbl changes its return type, which CREATE OR REPLACE cannot do: the plan drops it, and before
-- it the default, the generated column g, the check, the index and the view that call it, and
-- a_quad, whose standard-SQL body calls it and does not change; it puts them back after.
-- tripled changes its body under the stored generated column h, the check t_h_check and the
-- index t_tripled, which are computed again. total reads s.n, whose type changes. old goes with
-- old_count, which reads it, and fresh comes with seed, which its default calls. The names run
-- against the order of the plan: a_quad needs dbl, fresh needs seed, old_count needs old.
CREATE FUNCTION dbl(x integer) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT x * 2';
CREATE FUNCTION tripled(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 4';
CREATE FUNCTION a_quad(x integer) RETURNS bigint LANGUAGE sql IMMUTABLE BEGIN ATOMIC SELECT dbl(x) * 2; END;
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL DEFAULT dbl(1),
  g bigint GENERATED ALWAYS AS (dbl(a)) STORED,
  h integer GENERATED ALWAYS AS (tripled(a)) STORED,
  CONSTRAINT t_a_check CHECK (dbl(a) < 1000),
  CONSTRAINT t_h_check CHECK (tripled(a) < 1000));
CREATE INDEX t_dbl ON t (dbl(a));
CREATE INDEX t_tripled ON t (tripled(a));
CREATE VIEW v AS SELECT id, dbl(a) AS d FROM t;
CREATE TABLE s (id text PRIMARY KEY, n bigint);
CREATE FUNCTION total() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(n) FROM s; END;
CREATE TABLE child (id text PRIMARY KEY, t_id text REFERENCES t);
CREATE FUNCTION seed() RETURNS integer LANGUAGE sql AS 'SELECT 42';
CREATE TABLE fresh (id text PRIMARY KEY, n integer DEFAULT seed());

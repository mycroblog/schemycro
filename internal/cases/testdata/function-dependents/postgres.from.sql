-- SPDX-License-Identifier: MIT
CREATE FUNCTION dbl(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 2';
CREATE FUNCTION tripled(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 3';
CREATE FUNCTION a_quad(x integer) RETURNS bigint LANGUAGE sql IMMUTABLE BEGIN ATOMIC SELECT dbl(x) * 2; END;
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL DEFAULT dbl(1),
  g integer GENERATED ALWAYS AS (dbl(a)) STORED,
  h integer GENERATED ALWAYS AS (tripled(a)) STORED,
  CONSTRAINT t_a_check CHECK (dbl(a) < 1000),
  CONSTRAINT t_h_check CHECK (tripled(a) < 1000));
CREATE INDEX t_dbl ON t (dbl(a));
CREATE INDEX t_tripled ON t (tripled(a));
CREATE VIEW v AS SELECT id, dbl(a) AS d FROM t;
CREATE TABLE s (id text PRIMARY KEY, n integer);
CREATE FUNCTION total() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(n) FROM s; END;
CREATE TABLE child (id text PRIMARY KEY, t_id text REFERENCES t);
CREATE TABLE old (id text PRIMARY KEY);
CREATE FUNCTION old_count() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM old; END;

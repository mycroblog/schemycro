-- SPDX-License-Identifier: MIT
-- pt widens x, which PostgreSQL refuses while columns hold pt: t.p, t.ps, t.b (through bounds) and
-- u.s are cast to text and back, and v, which reads x, is dropped and created. pt loses label,
-- read by w, and gains z. gone goes; fresh comes, with a column of it. pair gains an attribute
-- of pos, a domain the plan creates. tag drops old, which vt reads.
CREATE TYPE pt AS (x bigint, y integer, z integer);
CREATE TYPE bounds AS (lo pt, hi pt);
CREATE TYPE fresh AS (k text);
CREATE TABLE t (id integer PRIMARY KEY, p pt, ps pt[], b bounds);
CREATE TABLE u (id integer, s pt, f fresh);
CREATE VIEW v AS SELECT id, (p).x AS x FROM t;
CREATE VIEW w AS SELECT id FROM u;
CREATE FUNCTION norm(q pt) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT abs(q.x) + abs(q.y)';
CREATE DOMAIN pos AS integer CHECK (VALUE > 0);
CREATE TYPE pair AS (a integer, b pos);
CREATE TYPE tag AS (k text);
CREATE TABLE tt (g tag);
CREATE VIEW vt AS SELECT (g).k AS x FROM tt;

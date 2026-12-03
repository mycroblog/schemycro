-- SPDX-License-Identifier: MIT
CREATE TYPE pt AS (x integer, y integer, label text COLLATE "C");
CREATE TYPE bounds AS (lo pt, hi pt);
CREATE TYPE gone AS (a integer);
CREATE TABLE t (id integer PRIMARY KEY, p pt, ps pt[], b bounds);
CREATE TABLE u (id integer, s pt);
CREATE VIEW v AS SELECT id, (p).x AS x FROM t;
CREATE VIEW w AS SELECT id, (s).label AS label FROM u;
CREATE FUNCTION norm(q pt) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT abs(q.x) + abs(q.y)';
CREATE TYPE pair AS (a integer);
CREATE TYPE tag AS (k text, old text);
CREATE TABLE tt (g tag);
CREATE VIEW vt AS SELECT (g).old AS x FROM tt;

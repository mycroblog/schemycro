-- SPDX-License-Identifier: MIT
-- t grants more, with the grant option, and its columns change; u goes back to the defaults; the
-- owner of w loses TRUNCATE; x loses the grant option; v renames a column, so it is dropped and
-- created again, and keeps its grant, gaining one on a column; m and s grant; f no longer runs
-- for PUBLIC; f2 changes its result, so it is dropped and created again, and keeps its grant; d
-- is no longer usable by PUBLIC; d2 changes its base type, so it is dropped and created again,
-- and keeps its grant; pt is no longer usable by PUBLIC; span goes back to the defaults.
CREATE TABLE t (id integer PRIMARY KEY, a text, b text);
GRANT SELECT, INSERT ON t TO pg_monitor WITH GRANT OPTION;
GRANT SELECT (a), UPDATE (b) ON t TO pg_read_all_stats;
GRANT SELECT (b) ON t TO pg_monitor;
CREATE TABLE u (id integer);
CREATE TABLE w (id integer);
REVOKE TRUNCATE ON w FROM CURRENT_USER;
CREATE TABLE x (id integer);
GRANT SELECT ON x TO pg_monitor;
CREATE VIEW v AS SELECT id, a AS label FROM t;
GRANT SELECT ON v TO PUBLIC;
GRANT SELECT (id) ON v TO pg_monitor;
CREATE MATERIALIZED VIEW m AS SELECT id FROM t;
GRANT SELECT ON m TO pg_monitor;
CREATE SEQUENCE s;
GRANT USAGE ON SEQUENCE s TO pg_monitor;
CREATE FUNCTION f() RETURNS integer LANGUAGE sql AS 'SELECT 1';
REVOKE EXECUTE ON FUNCTION f() FROM PUBLIC;
CREATE FUNCTION f2(x integer) RETURNS bigint LANGUAGE sql AS 'SELECT x';
GRANT EXECUTE ON FUNCTION f2(integer) TO pg_monitor;
CREATE DOMAIN d AS integer;
REVOKE USAGE ON DOMAIN d FROM PUBLIC;
CREATE DOMAIN d2 AS bigint;
GRANT USAGE ON DOMAIN d2 TO pg_monitor WITH GRANT OPTION;
CREATE TYPE pt AS (x integer);
REVOKE USAGE ON TYPE pt FROM PUBLIC;
CREATE TYPE span AS RANGE (SUBTYPE = integer);

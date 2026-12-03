-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a integer, b integer, c text, d text);
CREATE FUNCTION f(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x + 1';
CREATE STATISTICS s_gone ON a, b FROM t;
CREATE STATISTICS s_changed (ndistinct) ON a, b FROM t;
CREATE STATISTICS s_target ON a, c FROM t;
ALTER STATISTICS s_target SET STATISTICS 500;
CREATE STATISTICS s_typed ON b, d FROM t;
ALTER STATISTICS s_typed SET STATISTICS 300;
CREATE STATISTICS s_called ON (f(a)), c FROM t;

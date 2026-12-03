-- SPDX-License-Identifier: MIT
-- s_gone goes, s_changed changes its kinds, s_target its statistics target, and s_new comes with
-- a target. t.d changes type, which resets the target of s_typed, which uses it; f changes its
-- result type under s_called, so both are dropped and created again.
CREATE TABLE t (id text PRIMARY KEY, a integer, b integer, c text, d varchar(20));
CREATE FUNCTION f(x integer) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT x + 1';
CREATE STATISTICS s_changed (ndistinct, dependencies) ON a, b FROM t;
CREATE STATISTICS s_target ON a, c FROM t;
ALTER STATISTICS s_target SET STATISTICS 100;
CREATE STATISTICS s_typed ON b, d FROM t;
ALTER STATISTICS s_typed SET STATISTICS 300;
CREATE STATISTICS s_called ON (f(a)), c FROM t;
CREATE STATISTICS s_new ON b, c FROM t;
ALTER STATISTICS s_new SET STATISTICS 200;

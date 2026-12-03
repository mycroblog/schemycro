-- SPDX-License-Identifier: MIT
-- t.a changes type: v, which reads it, is dropped and created again, so is total, whose
-- standard-SQL body reads v, and counted and a_twice, which call total; m, a materialized view
-- of t, and stored, which reads it, the same. label changes its result type under labelled,
-- which calls it. The plan drops each before what it needs and creates it after.
CREATE TABLE t (id text PRIMARY KEY, a bigint);
CREATE VIEW v AS SELECT id, a FROM t;
CREATE FUNCTION total() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM v; END;
CREATE VIEW counted AS SELECT total() AS n;
CREATE FUNCTION a_twice() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT total() * 2; END;
CREATE MATERIALIZED VIEW m AS SELECT id, a FROM t;
CREATE FUNCTION stored() RETURNS bigint LANGUAGE sql STABLE BEGIN ATOMIC SELECT count(*) FROM m; END;
CREATE FUNCTION label(x text) RETURNS varchar LANGUAGE sql IMMUTABLE AS 'SELECT ''#'' || x';
CREATE VIEW labelled AS SELECT label(id) AS l FROM t;

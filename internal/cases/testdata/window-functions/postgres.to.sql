-- SPDX-License-Identifier: MIT
-- rn changes its cost, which CREATE OR REPLACE makes. turned becomes an ordinary function, which it
-- cannot: turned is dropped and created again, with w dropped before and created after. gone goes,
-- and rank1 comes, with a view that calls it.
CREATE FUNCTION rn() RETURNS bigint LANGUAGE internal WINDOW IMMUTABLE COST 5 AS 'window_row_number';
CREATE FUNCTION turned() RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT 1::bigint';
CREATE FUNCTION rank1() RETURNS bigint LANGUAGE internal WINDOW IMMUTABLE AS 'window_rank';
CREATE TABLE t (id integer PRIMARY KEY, a text);
CREATE VIEW v AS SELECT id, rn() OVER (ORDER BY id) AS n FROM t;
CREATE VIEW w AS SELECT id, turned() AS n FROM t;
CREATE VIEW r AS SELECT id, rank1() OVER (ORDER BY a) AS k FROM t;

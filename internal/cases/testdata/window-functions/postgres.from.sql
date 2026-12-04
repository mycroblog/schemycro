-- SPDX-License-Identifier: MIT
CREATE FUNCTION rn() RETURNS bigint LANGUAGE internal WINDOW IMMUTABLE AS 'window_row_number';
CREATE FUNCTION turned() RETURNS bigint LANGUAGE internal WINDOW IMMUTABLE AS 'window_row_number';
CREATE FUNCTION gone() RETURNS bigint LANGUAGE internal WINDOW IMMUTABLE AS 'window_row_number';
CREATE TABLE t (id integer PRIMARY KEY, a text);
CREATE VIEW v AS SELECT id, rn() OVER (ORDER BY id) AS n FROM t;
CREATE VIEW w AS SELECT id, turned() OVER (ORDER BY id) AS n FROM t;

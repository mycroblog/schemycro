-- SPDX-License-Identifier: MIT
-- inc(integer) changes its body; its overload inc(text) goes and inc(bigint) comes; gone goes;
-- the procedure record changes its body and the procedure clear comes.
CREATE FUNCTION inc(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x + 2';
CREATE FUNCTION inc(x bigint) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT x + 1';
CREATE TABLE log (n integer);
CREATE PROCEDURE record(x integer) LANGUAGE plpgsql AS $$BEGIN INSERT INTO log VALUES (inc(x)); END$$;
CREATE PROCEDURE clear() LANGUAGE sql AS 'DELETE FROM log';

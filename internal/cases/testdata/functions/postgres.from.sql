-- SPDX-License-Identifier: MIT
CREATE FUNCTION inc(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x + 1';
CREATE FUNCTION inc(x text) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT x || ''+''';
CREATE FUNCTION gone() RETURNS integer LANGUAGE sql AS 'SELECT 1';
CREATE TABLE log (n integer);
CREATE PROCEDURE record(x integer) LANGUAGE plpgsql AS $$BEGIN INSERT INTO log VALUES (x); END$$;

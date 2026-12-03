-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, b text);
CREATE FUNCTION twice(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 2';
CREATE MATERIALIZED VIEW gone AS SELECT id FROM t;
CREATE MATERIALIZED VIEW changed AS SELECT id, a FROM t;
CREATE INDEX changed_a ON changed (a);
CREATE VIEW reader AS SELECT id FROM changed;
CREATE MATERIALIZED VIEW indexed AS SELECT id, a, b FROM t;
CREATE INDEX indexed_gone ON indexed (b);
CREATE INDEX indexed_unique ON indexed (id);
CREATE MATERIALIZED VIEW doubled AS SELECT id, twice(a) AS d FROM t;
CREATE MATERIALIZED VIEW stored WITH (fillfactor = 90) AS SELECT id FROM t;

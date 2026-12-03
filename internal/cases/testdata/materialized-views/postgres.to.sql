-- SPDX-License-Identifier: MIT
-- gone goes and new comes; changed changes its query, under the view reader, and comes back
-- with its index; indexed keeps its query and changes its indexes; doubled calls twice, whose
-- body changes, so its rows are computed again; stored changes its options.
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, b text);
CREATE FUNCTION twice(x integer) RETURNS integer LANGUAGE sql IMMUTABLE AS 'SELECT x * 3';
CREATE MATERIALIZED VIEW new AS SELECT id, b FROM t;
CREATE INDEX new_b ON new (b);
CREATE MATERIALIZED VIEW changed AS SELECT id, a, b FROM t;
CREATE INDEX changed_a ON changed (a);
CREATE VIEW reader AS SELECT id FROM changed;
CREATE MATERIALIZED VIEW indexed AS SELECT id, a, b FROM t;
CREATE UNIQUE INDEX indexed_unique ON indexed (id);
CREATE INDEX indexed_new ON indexed (a);
CREATE MATERIALIZED VIEW doubled AS SELECT id, twice(a) AS d FROM t;
CREATE MATERIALIZED VIEW stored WITH (fillfactor = 70) AS SELECT id FROM t;

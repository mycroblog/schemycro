-- SPDX-License-Identifier: MIT
-- m stays: a goes back to the default storage and moves to lz4, b changes its statistics target
-- and options, and id gets options. r reads c too, so it is created again, and gets its settings
-- back with a new one on c. n comes with settings of its own.
CREATE TABLE t (id integer PRIMARY KEY, a text, b integer, c text);
CREATE MATERIALIZED VIEW m AS SELECT id, a, b FROM t;
ALTER MATERIALIZED VIEW m ALTER COLUMN a SET COMPRESSION lz4, ALTER COLUMN b SET STATISTICS 100,
  ALTER COLUMN b SET (n_distinct_inherited = 5), ALTER COLUMN id SET (n_distinct = -1);
CREATE MATERIALIZED VIEW r AS SELECT id, a, c FROM t;
ALTER MATERIALIZED VIEW r ALTER COLUMN a SET STORAGE MAIN, ALTER COLUMN id SET STATISTICS 50,
  ALTER COLUMN c SET STORAGE EXTERNAL;
CREATE MATERIALIZED VIEW n AS SELECT id FROM t;
ALTER MATERIALIZED VIEW n ALTER COLUMN id SET STATISTICS 10;

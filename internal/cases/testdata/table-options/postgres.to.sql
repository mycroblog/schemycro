-- SPDX-License-Identifier: MIT
-- t.a changes its storage, compression, statistics target and options; t.c changes its type,
-- which resets its storage, and keeps it; t.d comes with options; t.g reads t.c,
-- so it is dropped and added again, and keeps its storage. u changes its storage
-- parameters and its replica identity; l becomes logged; n comes unlogged with a parameter; ri
-- changes its primary key, whose index is its replica identity.
CREATE TABLE t (id text PRIMARY KEY, a text STORAGE MAIN, c varchar(50) STORAGE EXTERNAL, d text STORAGE EXTERNAL,
  g text STORAGE EXTERNAL GENERATED ALWAYS AS (c || '!') STORED);
ALTER TABLE t ALTER COLUMN a SET STATISTICS 100, ALTER COLUMN a SET (n_distinct = 5, n_distinct_inherited = 3);
CREATE TABLE u (id integer, b text) WITH (fillfactor = 80);
CREATE TABLE l (id integer);
CREATE UNLOGGED TABLE n (id integer) WITH (autovacuum_enabled = false);
CREATE TABLE ri (id integer, a text NOT NULL, PRIMARY KEY (id, a));
ALTER TABLE ri REPLICA IDENTITY USING INDEX ri_pkey;

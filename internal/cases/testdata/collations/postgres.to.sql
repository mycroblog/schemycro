-- SPDX-License-Identifier: MIT
-- ci changes its strength, so the column t.a, its unique constraint and its index, the index
-- t_b and the check that name it, and the view v, which reads t.a and names ci, are built
-- again with the new ci; gone goes; fresh comes, with a column that uses it.
CREATE COLLATION ci (provider = icu, locale = 'und-u-ks-level1', deterministic = false);
CREATE COLLATION fresh (provider = builtin, locale = 'C.UTF-8');
CREATE TABLE t (id integer PRIMARY KEY, a text COLLATE ci UNIQUE, b text, CHECK ((b COLLATE ci) <> 'x'),
  c text COLLATE fresh);
CREATE INDEX t_a ON t (a);
CREATE INDEX t_b ON t (b COLLATE ci);
CREATE VIEW v AS SELECT id, a, b COLLATE ci AS bc FROM t;

-- SPDX-License-Identifier: MIT
CREATE COLLATION ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
CREATE COLLATION gone (provider = libc, locale = 'C');
CREATE TABLE t (id integer PRIMARY KEY, a text COLLATE ci UNIQUE, b text, CHECK ((b COLLATE ci) <> 'x'));
CREATE INDEX t_a ON t (a);
CREATE INDEX t_b ON t (b COLLATE ci);
CREATE VIEW v AS SELECT id, a, b COLLATE ci AS bc FROM t;

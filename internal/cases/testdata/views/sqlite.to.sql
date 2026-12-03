-- SPDX-License-Identifier: MIT
-- gone is dropped, added is created, filtered changes its condition, kept stays.
CREATE TABLE t (id TEXT PRIMARY KEY, a INTEGER NOT NULL, b TEXT);
CREATE VIEW added AS SELECT id, upper(b) AS ub FROM t;
CREATE VIEW filtered AS SELECT id, a FROM t WHERE a > 1;
CREATE VIEW kept AS SELECT id, b FROM t;

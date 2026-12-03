-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, b text);
CREATE VIEW gone AS SELECT id FROM t;
CREATE VIEW widened AS SELECT id, a FROM t;
CREATE VIEW filtered AS SELECT id, a FROM t WHERE a > 0;
CREATE VIEW guarded WITH (security_barrier = true) AS SELECT id, a FROM t WHERE a > 0;
CREATE VIEW kept AS SELECT id, b FROM t;

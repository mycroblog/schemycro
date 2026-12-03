-- SPDX-License-Identifier: MIT
-- CREATE OR REPLACE VIEW makes these changes: widened gains a column at the end, filtered changes
-- its condition, guarded changes its options. gone is dropped, added is created, kept stays.
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, b text);
CREATE VIEW added AS SELECT id, upper(b) AS ub FROM t;
CREATE VIEW widened AS SELECT id, a, b FROM t;
CREATE VIEW filtered AS SELECT id, a FROM t WHERE a > 1;
CREATE VIEW guarded WITH (check_option = local, security_invoker = true) AS SELECT id, a FROM t WHERE a > 0;
CREATE VIEW kept AS SELECT id, b FROM t;

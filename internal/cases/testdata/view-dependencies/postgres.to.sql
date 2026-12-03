-- SPDX-License-Identifier: MIT
-- The plan must drop views before what they read changes and create them after, in dependency
-- order, whatever the order of their names: t.a changes type under b_mid and a_top, and under
-- the generated column g that b_mid reads; old goes with b_old and a_old; b_renamed renames a
-- column, which CREATE OR REPLACE VIEW cannot do, under a_reader. untouched stays as it is.
CREATE TABLE t (id text PRIMARY KEY, a bigint NOT NULL, b text,
  g bigint GENERATED ALWAYS AS (a + 1) STORED);
CREATE VIEW b_mid AS SELECT id, a, g FROM t;
CREATE VIEW a_top AS SELECT id, a FROM b_mid WHERE g > 0;
CREATE VIEW b_renamed AS SELECT id, b AS body FROM t;
CREATE VIEW a_reader AS SELECT id FROM b_renamed;
CREATE VIEW untouched AS SELECT id, b FROM t;

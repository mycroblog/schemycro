-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a integer NOT NULL, b text,
  g integer GENERATED ALWAYS AS (a + 1) STORED);
CREATE TABLE old (id text PRIMARY KEY);
CREATE VIEW b_mid AS SELECT id, a, g FROM t;
CREATE VIEW a_top AS SELECT id, a FROM b_mid WHERE g > 0;
CREATE VIEW b_old AS SELECT id FROM old;
CREATE VIEW a_old AS SELECT id FROM b_old;
CREATE VIEW b_renamed AS SELECT id, b FROM t;
CREATE VIEW a_reader AS SELECT id FROM b_renamed;
CREATE VIEW untouched AS SELECT id, b FROM t;

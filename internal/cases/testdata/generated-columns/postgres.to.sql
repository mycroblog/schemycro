-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a integer,
  expr integer GENERATED ALWAYS AS (a + 10) STORED,
  to_plain integer,
  to_generated integer GENERATED ALWAYS AS (a * 2) STORED
);
CREATE INDEX t_to_generated ON t (to_generated);

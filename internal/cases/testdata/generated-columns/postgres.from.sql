-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a integer,
  expr integer GENERATED ALWAYS AS (a + 1) STORED,
  to_plain integer GENERATED ALWAYS AS (a + 2) STORED,
  to_generated integer
);
CREATE INDEX t_to_generated ON t (to_generated);

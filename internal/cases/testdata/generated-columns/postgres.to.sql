-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a integer,
  expr integer GENERATED ALWAYS AS (a + 10) STORED,
  to_plain integer,
  to_stored integer GENERATED ALWAYS AS (a + 3) STORED,
  to_generated integer GENERATED ALWAYS AS (a * 2) STORED
);
CREATE INDEX t_to_generated ON t (to_generated);
ALTER TABLE t ADD CONSTRAINT t_to_stored_check CHECK (to_stored > 0);

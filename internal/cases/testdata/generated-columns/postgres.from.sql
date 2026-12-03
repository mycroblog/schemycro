-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a integer,
  expr integer GENERATED ALWAYS AS (a + 1) STORED,
  to_plain integer GENERATED ALWAYS AS (a + 2) STORED,
  to_stored integer GENERATED ALWAYS AS (a + 3) VIRTUAL,
  to_generated integer
);
CREATE INDEX t_to_generated ON t (to_generated);
ALTER TABLE t ADD CONSTRAINT t_to_stored_check CHECK (to_stored > 0);

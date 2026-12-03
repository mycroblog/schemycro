-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  id text PRIMARY KEY,
  n text CONSTRAINT t_n_check CHECK (n <> ''),
  stored integer GENERATED ALWAYS AS (length(n)) STORED,
  virtual integer GENERATED ALWAYS AS (length(n)) VIRTUAL
);
CREATE INDEX t_lower_n ON t (lower(n)) WHERE n IS NOT NULL;
CREATE INDEX t_stored ON t (stored);

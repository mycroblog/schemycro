-- SPDX-License-Identifier: MIT
CREATE TABLE r (id text PRIMARY KEY, required text NOT NULL);
CREATE TABLE t (
  id text PRIMARY KEY,
  plain text,
  n integer NOT NULL DEFAULT 0,
  g integer GENERATED ALWAYS AS (length(id)) STORED,
  r_id text REFERENCES r (id)
);

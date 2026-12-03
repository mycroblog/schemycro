-- SPDX-License-Identifier: MIT
CREATE TABLE kept (id text PRIMARY KEY);
CREATE TABLE added (
  id text PRIMARY KEY,
  kept_id text NOT NULL REFERENCES kept (id),
  n integer CHECK (n > 0)
);
CREATE INDEX added_kept_id ON added (kept_id);

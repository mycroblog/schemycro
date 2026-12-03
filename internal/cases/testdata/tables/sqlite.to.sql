-- SPDX-License-Identifier: MIT
CREATE TABLE kept (id TEXT PRIMARY KEY);
CREATE TABLE added (
  id TEXT PRIMARY KEY,
  kept_id TEXT NOT NULL REFERENCES kept (id),
  n INTEGER CHECK (n > 0)
) STRICT;
CREATE INDEX added_kept_id ON added (kept_id);

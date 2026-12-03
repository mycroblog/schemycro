-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  id TEXT PRIMARY KEY,
  plain TEXT,
  "Quoted" TEXT DEFAULT 'x' CHECK ("Quoted" <> ''),
  n INTEGER NOT NULL DEFAULT 0,
  v INTEGER AS (length(id)) VIRTUAL,
  r_id TEXT REFERENCES r (id)
);
CREATE TABLE r (id TEXT PRIMARY KEY, required TEXT NOT NULL);

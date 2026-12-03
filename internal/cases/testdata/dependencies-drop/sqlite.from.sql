-- SPDX-License-Identifier: MIT
CREATE TABLE a_child (
  id TEXT PRIMARY KEY,
  parent_id TEXT REFERENCES b_parent (id),
  base_code TEXT REFERENCES base (code)
);
CREATE TABLE b_parent (id TEXT PRIMARY KEY, a_child_id TEXT REFERENCES a_child (id));
CREATE TABLE base (id TEXT PRIMARY KEY, code TEXT UNIQUE);
CREATE INDEX base_code_id ON base (code, id);

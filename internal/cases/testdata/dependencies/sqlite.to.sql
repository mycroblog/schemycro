-- SPDX-License-Identifier: MIT
-- The plan must order what depends on what, whatever the order of the tables' names: a_child
-- and b_parent reference each other, and a_child references a unique constraint on a column
-- that base gains, which rebuilds base.
CREATE TABLE a_child (
  id TEXT PRIMARY KEY,
  parent_id TEXT REFERENCES b_parent (id),
  base_code TEXT REFERENCES base (code)
);
CREATE TABLE b_parent (id TEXT PRIMARY KEY, a_child_id TEXT REFERENCES a_child (id));
CREATE TABLE base (id TEXT PRIMARY KEY, code TEXT UNIQUE);
CREATE INDEX base_code_id ON base (code, id);

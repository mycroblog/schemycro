-- SPDX-License-Identifier: MIT
-- The plan must order what depends on what, whatever the order of the tables' names: a_child
-- references b_parent and b_parent references a_child (a cycle, which the DDL can only close with
-- ALTER TABLE), and a_child references a unique constraint on a column that base gains.
CREATE TABLE base (id text PRIMARY KEY, code text CONSTRAINT base_code_key UNIQUE);
CREATE INDEX base_code_id ON base (code, id);
CREATE TABLE b_parent (id text PRIMARY KEY, a_child_id text);
CREATE TABLE a_child (
  id text PRIMARY KEY,
  parent_id text REFERENCES b_parent (id),
  base_code text REFERENCES base (code)
);
ALTER TABLE b_parent ADD CONSTRAINT b_parent_a_child_id_fkey FOREIGN KEY (a_child_id) REFERENCES a_child (id);

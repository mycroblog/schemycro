-- SPDX-License-Identifier: MIT
CREATE TABLE base (id text PRIMARY KEY, code text CONSTRAINT base_code_key UNIQUE);
CREATE INDEX base_code_id ON base (code, id);
CREATE TABLE b_parent (id text PRIMARY KEY, a_child_id text);
CREATE TABLE a_child (
  id text PRIMARY KEY,
  parent_id text REFERENCES b_parent (id),
  base_code text REFERENCES base (code)
);
ALTER TABLE b_parent ADD CONSTRAINT b_parent_a_child_id_fkey FOREIGN KEY (a_child_id) REFERENCES a_child (id);

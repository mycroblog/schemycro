-- SPDX-License-Identifier: MIT
-- t_b changes and keeps its comment. t gains a deferrable unique constraint with a comment, which
-- an online plan adds with USING INDEX, and a temporal one, which USING INDEX cannot take.
CREATE TABLE t (
  id integer PRIMARY KEY, a integer, b integer, r tstzrange, s int4range,
  CONSTRAINT t_a_key UNIQUE (a) DEFERRABLE INITIALLY DEFERRED,
  CONSTRAINT t_r_key UNIQUE (s, r WITHOUT OVERLAPS)
);
CREATE INDEX t_b ON t (b, a);
COMMENT ON INDEX t_b IS 'kept across the change';
COMMENT ON CONSTRAINT t_a_key ON t IS 'added after the commit';

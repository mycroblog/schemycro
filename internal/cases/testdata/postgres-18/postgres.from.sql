-- SPDX-License-Identifier: MIT
CREATE TABLE p (id integer PRIMARY KEY);
CREATE TABLE t (
  id integer PRIMARY KEY, n text, qid integer, a integer, r tstzrange, s int4range,
  to_stored integer GENERATED ALWAYS AS (a + 3) VIRTUAL,
  virtual integer GENERATED ALWAYS AS (length(n)) VIRTUAL
);
ALTER TABLE t ADD CONSTRAINT t_to_stored_check CHECK (to_stored > 0);
COMMENT ON COLUMN t.to_stored IS 'kept across the change';

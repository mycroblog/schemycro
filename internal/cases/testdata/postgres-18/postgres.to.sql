-- SPDX-License-Identifier: MIT
-- What PostgreSQL 17 cannot write, which runs on 18 and later. to_stored becomes stored under a
-- check and keeps its comment; n changes type under a virtual generated column. t gains a
-- temporal unique constraint, which an online plan keeps in the transaction as USING INDEX
-- cannot take it, and a foreign key NOT ENFORCED, which its rows break and which stays so.
CREATE TABLE p (id integer PRIMARY KEY);
CREATE TABLE t (
  id integer PRIMARY KEY, n varchar(20), qid integer, a integer, r tstzrange, s int4range,
  to_stored integer GENERATED ALWAYS AS (a + 3) STORED,
  virtual integer GENERATED ALWAYS AS (length(n)) VIRTUAL,
  CONSTRAINT t_r_key UNIQUE (s, r WITHOUT OVERLAPS),
  CONSTRAINT t_qid_fkey FOREIGN KEY (qid) REFERENCES p NOT ENFORCED
);
ALTER TABLE t ADD CONSTRAINT t_to_stored_check CHECK (to_stored > 0);
COMMENT ON COLUMN t.to_stored IS 'kept across the change';

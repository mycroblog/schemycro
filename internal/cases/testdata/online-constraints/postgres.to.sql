-- SPDX-License-Identifier: MIT
-- t gains a check and a foreign key that hold for its rows, which an online plan adds NOT VALID
-- and validates after the commit; and a check that its rows break, declared NOT VALID, which
-- stays as declared.
CREATE TABLE p (id integer PRIMARY KEY);
CREATE TABLE t (
  id integer PRIMARY KEY, pid integer, qid integer, a integer, b integer,
  CONSTRAINT t_a_check CHECK (a > 0),
  CONSTRAINT t_pid_fkey FOREIGN KEY (pid) REFERENCES p
);
ALTER TABLE t ADD CONSTRAINT t_b_check CHECK (b > 0) NOT VALID;

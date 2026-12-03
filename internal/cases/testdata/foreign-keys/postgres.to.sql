-- SPDX-License-Identifier: MIT
CREATE TABLE p (id text PRIMARY KEY, code text UNIQUE, other text UNIQUE);
CREATE TABLE c (
  id text PRIMARY KEY,
  p_id text CONSTRAINT c_p_id_fkey REFERENCES p (id) ON DELETE CASCADE,
  p_code text,
  p_other text REFERENCES p (other)
);

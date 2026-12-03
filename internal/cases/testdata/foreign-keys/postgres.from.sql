-- SPDX-License-Identifier: MIT
CREATE TABLE p (id text PRIMARY KEY, code text UNIQUE, other text UNIQUE);
CREATE TABLE c (
  id text PRIMARY KEY,
  p_id text CONSTRAINT c_p_id_fkey REFERENCES p (id),
  p_code text CONSTRAINT c_p_code_fkey REFERENCES p (code),
  p_other text
);

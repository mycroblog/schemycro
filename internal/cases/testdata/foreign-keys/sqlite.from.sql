-- SPDX-License-Identifier: MIT
CREATE TABLE p (id TEXT PRIMARY KEY, code TEXT UNIQUE, other TEXT UNIQUE);
CREATE TABLE c (
  id TEXT PRIMARY KEY,
  p_id TEXT CONSTRAINT c_p_id REFERENCES p (id),
  p_code TEXT REFERENCES p (code),
  p_other TEXT
);

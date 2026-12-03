-- SPDX-License-Identifier: MIT
CREATE TABLE p (
  id bigint, code text,
  CONSTRAINT p_pkey PRIMARY KEY (id) INCLUDE (code),
  CONSTRAINT p_code_key UNIQUE NULLS NOT DISTINCT (code)
);
CREATE TABLE c (
  id bigint PRIMARY KEY,
  p_id bigint REFERENCES p (id),
  p_code text REFERENCES p (code),
  parent bigint REFERENCES c (id)
);

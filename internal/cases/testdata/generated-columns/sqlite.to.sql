-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a INTEGER,
  expr INTEGER AS (a + 10),
  to_stored INTEGER GENERATED ALWAYS AS (a + 2) STORED,
  to_plain INTEGER,
  to_generated INTEGER AS (a * 2)
);

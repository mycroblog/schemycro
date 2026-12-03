-- SPDX-License-Identifier: MIT
CREATE TABLE t (
  a INTEGER,
  expr INTEGER AS (a + 1),
  to_stored INTEGER AS (a + 2) VIRTUAL,
  to_plain INTEGER AS (a + 3) STORED,
  to_generated INTEGER
);

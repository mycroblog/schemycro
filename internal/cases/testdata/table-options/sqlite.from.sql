-- SPDX-License-Identifier: MIT
CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER);
CREATE INDEX t_n ON t (n);

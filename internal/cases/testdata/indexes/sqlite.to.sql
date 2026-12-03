-- SPDX-License-Identifier: MIT
CREATE TABLE t (a TEXT, b TEXT, c TEXT, d TEXT);
CREATE INDEX t_changed ON t (b, a);
CREATE UNIQUE INDEX t_unique ON t (c);
CREATE INDEX t_partial ON t (d) WHERE d <> '';
CREATE INDEX t_added ON t (b);
CREATE UNIQUE INDEX t_added_unique ON t (lower(d));

-- SPDX-License-Identifier: MIT
CREATE TABLE t (a TEXT, b TEXT, c TEXT, d TEXT);
CREATE INDEX t_gone ON t (a);
CREATE INDEX t_changed ON t (a, b);
CREATE INDEX t_unique ON t (c);
CREATE INDEX t_partial ON t (d) WHERE d IS NOT NULL;

-- SPDX-License-Identifier: MIT
CREATE TABLE t (id integer PRIMARY KEY, a integer, b integer, r tstzrange, s int4range);
CREATE INDEX t_b ON t (b);
COMMENT ON INDEX t_b IS 'kept across the change';

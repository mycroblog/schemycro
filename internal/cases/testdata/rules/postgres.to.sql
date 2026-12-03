-- SPDX-License-Identifier: MIT
-- r_gone goes; r_changed gets a condition; r_typed reads t.m, whose type changes; v loses a
-- column, so it is created again, with r_view; r_called calls f, whose result type changes;
-- r_new comes.
CREATE TABLE t (id integer PRIMARY KEY, n integer, m bigint);
CREATE TABLE log (id integer, n bigint);
CREATE FUNCTION f(x bigint) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT x';
CREATE VIEW v AS SELECT id, n FROM t;
CREATE RULE r_changed AS ON UPDATE TO t WHERE NEW.n > 0 DO ALSO INSERT INTO log VALUES (NEW.id, NEW.n);
CREATE RULE r_typed AS ON INSERT TO t DO ALSO INSERT INTO log VALUES (NEW.id, NEW.m);
CREATE RULE r_view AS ON INSERT TO v DO INSTEAD INSERT INTO t (id, n) VALUES (NEW.id, NEW.n);
CREATE RULE r_called AS ON UPDATE TO log WHERE f(NEW.n) < 0 DO INSTEAD NOTHING;
CREATE RULE r_new AS ON DELETE TO log DO INSTEAD NOTHING;

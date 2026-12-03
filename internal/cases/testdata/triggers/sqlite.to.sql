-- SPDX-License-Identifier: MIT
-- t changes the type of n, which rebuilds it: its trigger t_logged goes with it and comes back,
-- a_u_copies, on u, names t and must not be there when the rebuild renames it, and v, which
-- reads t, is dropped and created again with its trigger v_insert. log_changed changes, log_gone
-- goes, and log_new comes.
CREATE TABLE t (id TEXT PRIMARY KEY, n TEXT);
CREATE TABLE log (id TEXT, what TEXT);
CREATE TABLE u (id TEXT PRIMARY KEY);
CREATE VIEW v AS SELECT id, n FROM t;
CREATE TRIGGER t_logged AFTER INSERT ON t BEGIN INSERT INTO log VALUES (new.id, 'insert'); END;
CREATE TRIGGER a_u_copies AFTER INSERT ON u BEGIN INSERT INTO t (id) VALUES (new.id); END;
CREATE TRIGGER v_insert INSTEAD OF INSERT ON v BEGIN INSERT INTO t VALUES (new.id, new.n); END;
CREATE TRIGGER log_changed AFTER DELETE ON log BEGIN SELECT 2; END;
CREATE TRIGGER log_new BEFORE INSERT ON log BEGIN SELECT 1; END;

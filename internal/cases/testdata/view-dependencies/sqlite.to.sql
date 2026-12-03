-- SPDX-License-Identifier: MIT
-- The plan must drop the views that read a rebuilt or dropped table, or such a view, before the
-- tables change, as SQLite checks every view when the rebuild renames its table, and create them
-- after, in dependency order, whatever the order of their names: t is rebuilt under b_mid and
-- a_top; old goes with b_old and a_old; b_renamed changes under a_reader. untouched reads s,
-- which does not change, and stays.
CREATE TABLE t (id TEXT PRIMARY KEY, a TEXT NOT NULL, b TEXT);
CREATE TABLE s (id TEXT PRIMARY KEY, b TEXT);
CREATE VIEW b_mid AS SELECT id, a FROM t;
CREATE VIEW a_top AS SELECT id, a FROM b_mid WHERE a > 0;
CREATE VIEW b_renamed AS SELECT id, b AS body FROM s;
CREATE VIEW a_reader AS SELECT id FROM b_renamed;
CREATE VIEW untouched AS SELECT id, b FROM s;

-- SPDX-License-Identifier: MIT
INSERT INTO doc (id, title, body) VALUES (1, 'alpha', 'first body'), (2, 'beta', 'second body');
INSERT INTO note (rowid, text) VALUES (3, 'one'), (5, 'two'), (9, 'three');
DELETE FROM note WHERE rowid = 5;
INSERT INTO memo VALUES ('gone with its table');
INSERT INTO keep VALUES ('kept', 'as is');
INSERT INTO tag VALUES ('red'), ('blue');

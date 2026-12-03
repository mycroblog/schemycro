-- SPDX-License-Identifier: MIT
INSERT INTO base (id, code) VALUES ('a', 'x');
INSERT INTO b_parent (id) VALUES ('p');
INSERT INTO a_child VALUES ('c', 'p', 'x');
UPDATE b_parent SET a_child_id = 'c';

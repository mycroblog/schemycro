-- SPDX-License-Identifier: MIT
INSERT INTO t VALUES (1, ROW(1, 2, 'a'), ARRAY[ROW(3, 4, 'b')::pt], ROW(ROW(5, 6, 'c')::pt, ROW(7, 8, 'd')::pt)::bounds);
INSERT INTO u VALUES (1, ROW(9, 10, 'e'));
INSERT INTO tt VALUES (ROW('a', 'b'));

-- SPDX-License-Identifier: MIT
INSERT INTO p VALUES (1);
INSERT INTO t (id, n, qid, a, r, s) VALUES
  (1, 'abc', 7, 1, tstzrange('2026-01-01', '2026-02-01'), int4range(1, 2)),
  (2, 'de', NULL, 2, tstzrange('2026-02-01', '2026-03-01'), int4range(1, 2));

-- SPDX-License-Identifier: MIT
-- mood gains meh between its labels and happy after them, in place: t_m and v stay. level loses
-- max, which no row holds: it is dropped and created again, with l, ls and ld, of the domain lvl, cast
-- to text and back, and t_l, t_l_check, v and top dropped and created around it. state gains c, which
-- the new default of s uses: PostgreSQL refuses a label in the transaction that adds it, so state
-- is created again. empty gains its first label in place. gone goes with its column; fresh comes,
-- with a column of it.
CREATE TYPE mood AS ENUM ('sad', 'meh', 'ok', 'happy');
CREATE TYPE level AS ENUM ('low', 'mid', 'high');
CREATE TYPE state AS ENUM ('a', 'b', 'c');
CREATE TYPE empty AS ENUM ('first');
CREATE TYPE fresh AS ENUM ('new');
CREATE DOMAIN lvl AS level CHECK (VALUE <> 'low');
CREATE TABLE t (
  id integer PRIMARY KEY, m mood, ms mood[], l level DEFAULT 'mid', ls level[], ld lvl, s state DEFAULT 'c',
  e empty, f fresh
);
CREATE INDEX t_l ON t (l);
CREATE INDEX t_m ON t (m);
ALTER TABLE t ADD CONSTRAINT t_l_check CHECK (l <> 'low');
CREATE VIEW v AS SELECT id, l, m FROM t;
CREATE FUNCTION top(x level) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$SELECT x = 'high'$$;
COMMENT ON TYPE mood IS 'feeling';

-- SPDX-License-Identifier: MIT
CREATE TYPE mood AS ENUM ('sad', 'ok');
CREATE TYPE level AS ENUM ('low', 'mid', 'high', 'max');
CREATE TYPE state AS ENUM ('a', 'b');
CREATE TYPE gone AS ENUM ('x');
CREATE TYPE empty AS ENUM ();
CREATE DOMAIN lvl AS level CHECK (VALUE <> 'low');
CREATE TABLE t (
  id integer PRIMARY KEY, m mood, ms mood[], l level DEFAULT 'mid', ls level[], ld lvl, s state, g gone, e empty
);
CREATE INDEX t_l ON t (l);
CREATE INDEX t_m ON t (m);
ALTER TABLE t ADD CONSTRAINT t_l_check CHECK (l <> 'low');
CREATE VIEW v AS SELECT id, l, m FROM t;
CREATE FUNCTION top(x level) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$SELECT x = 'high'$$;
COMMENT ON TYPE mood IS 'feeling';

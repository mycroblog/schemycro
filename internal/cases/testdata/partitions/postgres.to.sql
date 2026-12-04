-- SPDX-License-Identifier: MIT
-- p gains a column and an index, which its partitions follow. p2026 gets another bound, which
-- detaches and attaches it again. pold becomes a table of its own, with what it had from p.
-- pdef goes. loose becomes a partition of p, after it gains p's new column and NOT NULL. p2028
-- comes with a check of its own. q changes its partition key and s becomes partitioned: both
-- are created again, with their partitions, and what reads or references s with them. f
-- changes, and the index on it is built again. g's parameter gets another name, which drops it,
-- the defaults, the index and the triggers that use it. The expression of gen changes. np, which
-- has no partitions, changes the type of the column gb reads, and the domain of e. gone goes with its partition. p
-- enables row security. k changes its partition key: k1, whose bound keeps its text, is detached
-- from it and attached to the new one.
CREATE FUNCTION f(integer) RETURNS integer IMMUTABLE LANGUAGE sql AS 'SELECT $1 + 2';
CREATE FUNCTION g(y integer) RETURNS integer IMMUTABLE LANGUAGE sql AS 'SELECT $1';
CREATE TABLE r (id integer PRIMARY KEY);
CREATE TABLE p (
  id integer NOT NULL, at date NOT NULL, rid integer REFERENCES r, a text, d integer DEFAULT g(0),
  gen integer GENERATED ALWAYS AS (id * 3) STORED, b integer,
  PRIMARY KEY (id, at), CHECK (id > 0)
) PARTITION BY RANGE (at);
CREATE INDEX p_rid ON p (rid);
CREATE INDEX p_a ON p (a);
CREATE TABLE p2025 PARTITION OF p FOR VALUES FROM ('2025-01-01') TO ('2026-01-01');
CREATE TABLE p2026 PARTITION OF p FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');
CREATE TABLE pold (
  id integer NOT NULL, at date NOT NULL, rid integer, a text, d integer DEFAULT g(0),
  gen integer GENERATED ALWAYS AS (id * 2) STORED,
  CONSTRAINT pold_pkey PRIMARY KEY (id, at), CONSTRAINT p_id_check CHECK (id > 0),
  CONSTRAINT p_rid_fkey FOREIGN KEY (rid) REFERENCES r
);
CREATE INDEX pold_rid_idx ON pold (rid);
CREATE INDEX pold_f_idx ON pold (f(id));
CREATE INDEX pold_g_idx ON pold (g(id));
CREATE TABLE loose PARTITION OF p FOR VALUES FROM ('2027-01-01') TO ('2028-01-01');
CREATE TABLE p2028 PARTITION OF p (CONSTRAINT p2028_a CHECK (a <> '')) FOR VALUES FROM ('2028-01-01') TO ('2029-01-01');
CREATE TABLE q (k integer, v text) PARTITION BY RANGE (k);
CREATE TABLE q1 PARTITION OF q FOR VALUES FROM (1) TO (10);
CREATE TABLE s (a integer PRIMARY KEY, b integer) PARTITION BY RANGE (a);
CREATE DOMAIN dm AS bigint;
CREATE TABLE np (a integer, e dm, b bigint, gb integer GENERATED ALWAYS AS (b * 2) STORED, d integer DEFAULT g(0)) PARTITION BY RANGE (a);
CREATE TABLE k (a integer, b integer) PARTITION BY RANGE (b);
CREATE TABLE k1 PARTITION OF k FOR VALUES FROM (0) TO (10);
CREATE TABLE sref (a integer REFERENCES s);
CREATE VIEW sv AS SELECT a FROM s;
CREATE TABLE s1 PARTITION OF s FOR VALUES FROM (0) TO (100);
CREATE TABLE a2 PARTITION OF s FOR VALUES FROM (100) TO (200);
COMMENT ON TABLE p2025 IS 'a partition that stays';
CREATE INDEX p_f ON p (f(id));
CREATE FUNCTION tg() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
CREATE INDEX p_g ON p (g(id));
CREATE TRIGGER p_tg BEFORE INSERT OR UPDATE ON p FOR EACH ROW WHEN (g(NEW.id) > 0) EXECUTE FUNCTION tg();
CREATE TRIGGER p_tg2 AFTER INSERT ON p FOR EACH ROW WHEN (g(NEW.id) > 0) EXECUTE FUNCTION tg();
CREATE POLICY p_pol ON p USING (id > 1);
COMMENT ON TABLE p IS 'events by date';
ALTER TABLE p ENABLE ROW LEVEL SECURITY;
GRANT SELECT ON p TO PUBLIC;
CREATE TABLE refp (id integer, at date, FOREIGN KEY (id, at) REFERENCES p);
COMMENT ON INDEX p_rid IS 'by r, again';

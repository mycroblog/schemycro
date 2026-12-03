-- SPDX-License-Identifier: MIT
-- t keeps its serial column; counter steps by 10, cycles and comes to be owned by u.id; gone goes with
-- the default of g that calls it; old goes with the sequence its column owns; loose, owned by
-- nothing, is kept apart from its new owner's table until that table exists; fresh comes with a
-- new table that calls it, and t gains a serial column.
CREATE TABLE t (id serial PRIMARY KEY, n integer, m serial);
CREATE SEQUENCE counter INCREMENT BY 10 CACHE 5 CYCLE;
CREATE TABLE u (id integer DEFAULT nextval('counter'), label text);
ALTER SEQUENCE counter OWNED BY u.id;
CREATE TABLE g (id integer);
CREATE SEQUENCE loose;
CREATE TABLE l (id integer);
ALTER SEQUENCE loose OWNED BY l.id;
CREATE SEQUENCE fresh START WITH 100;
CREATE TABLE f (id integer DEFAULT nextval('fresh'));

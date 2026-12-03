-- SPDX-License-Identifier: MIT
-- code widens its base type, so it is dropped and created again: t.c and t.a are cast to the old
-- base type and back, and v and shout, which use it, are dropped and created. ci changes its
-- collation, likewise. note changes its default, becomes NOT NULL, loses note_gone, changes
-- note_short and gains note_long, in place; flag can be null; gone goes; fresh comes, with
-- a column of it added to u and one of an array of it to ua, and a new table n that uses it.
CREATE FUNCTION is_short(x text) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT length(x) < 100';
CREATE DOMAIN code AS varchar(20) NOT NULL CONSTRAINT code_upper CHECK (VALUE = upper(VALUE));
CREATE DOMAIN note AS text DEFAULT 'empty' NOT NULL CONSTRAINT note_short CHECK (is_short(VALUE) AND VALUE <> 'x')
  CONSTRAINT note_long CHECK (length(VALUE) > 1);
CREATE DOMAIN flag AS boolean;
CREATE DOMAIN ci AS text COLLATE "POSIX";
CREATE DOMAIN fresh AS integer CHECK (VALUE > 0);
CREATE TABLE t (id integer PRIMARY KEY, c code DEFAULT 'X', n note, f flag, k ci, a code[], z fresh);
CREATE INDEX t_c ON t (c);
CREATE VIEW v AS SELECT id, c FROM t;
CREATE FUNCTION shout(x code) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT x || ''!''';
CREATE TABLE u (id integer, w fresh);
CREATE TABLE ua (id integer, ws fresh[]);
CREATE TABLE n (x fresh);

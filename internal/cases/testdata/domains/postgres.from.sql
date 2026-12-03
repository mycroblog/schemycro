-- SPDX-License-Identifier: MIT
CREATE FUNCTION is_short(x text) RETURNS boolean LANGUAGE sql IMMUTABLE AS 'SELECT length(x) < 100';
CREATE DOMAIN code AS varchar(10) NOT NULL CONSTRAINT code_upper CHECK (VALUE = upper(VALUE));
CREATE DOMAIN note AS text DEFAULT 'none' CONSTRAINT note_short CHECK (is_short(VALUE))
  CONSTRAINT note_gone CHECK (VALUE <> '');
CREATE DOMAIN flag AS boolean NOT NULL;
CREATE DOMAIN ci AS text COLLATE "C";
CREATE DOMAIN gone AS integer;
CREATE TABLE t (id integer PRIMARY KEY, c code DEFAULT 'X', n note, f flag, k ci, a code[]);
CREATE INDEX t_c ON t (c);
CREATE VIEW v AS SELECT id, c FROM t;
CREATE FUNCTION shout(x code) RETURNS text LANGUAGE sql IMMUTABLE AS 'SELECT x || ''!''';
CREATE TABLE u (id integer);
CREATE TABLE ua (id integer);

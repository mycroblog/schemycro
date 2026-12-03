-- SPDX-License-Identifier: MIT
CREATE TABLE t (id serial PRIMARY KEY, n integer);
CREATE SEQUENCE counter INCREMENT BY 1;
CREATE TABLE u (id integer DEFAULT nextval('counter'), label text);
CREATE SEQUENCE gone;
CREATE TABLE g (id integer DEFAULT nextval('gone'));
CREATE TABLE old (id bigserial);
CREATE SEQUENCE loose;

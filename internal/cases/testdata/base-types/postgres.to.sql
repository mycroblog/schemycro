-- SPDX-License-Identifier: MIT
-- tag gains typmod functions, which ALTER TYPE sets in place. word changes its storage, which
-- PostgreSQL would not change for its columns: it is dropped with its support functions and
-- created again, with w and ws cast to text and back. num gains receive and send functions, which
-- take or return it: it is created again too, with n cast, v and twice dropped and created around
-- it, and num_in and num_out get their comment and privileges back. tag_out gets a comment, and
-- PUBLIC loses USAGE on tag. The shell type later is completed: its output function, which comes
-- first and takes it, needs it as a shell. stub comes. gone goes with its column, and sized with
-- the typmod function of the schema it uses, after it.
CREATE TYPE word;
CREATE FUNCTION word_in(cstring) RETURNS word LANGUAGE internal IMMUTABLE STRICT AS 'textin';
CREATE FUNCTION word_out(word) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'textout';
CREATE TYPE word (INPUT = word_in, OUTPUT = word_out, LIKE = text, STORAGE = main);
CREATE TYPE tag;
CREATE FUNCTION tag_in(cstring) RETURNS tag LANGUAGE internal IMMUTABLE STRICT AS 'textin';
CREATE FUNCTION tag_out(tag) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'textout';
CREATE TYPE tag (INPUT = tag_in, OUTPUT = tag_out, LIKE = text,
  TYPMOD_IN = varchartypmodin, TYPMOD_OUT = varchartypmodout);
CREATE TYPE num;
CREATE FUNCTION num_in(cstring) RETURNS num LANGUAGE internal IMMUTABLE STRICT AS 'int4in';
CREATE FUNCTION num_out(num) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'int4out';
CREATE FUNCTION num_recv(internal) RETURNS num LANGUAGE internal IMMUTABLE STRICT AS 'int4recv';
CREATE FUNCTION num_send(num) RETURNS bytea LANGUAGE internal IMMUTABLE STRICT AS 'int4send';
CREATE TYPE num (INPUT = num_in, OUTPUT = num_out, RECEIVE = num_recv, SEND = num_send, LIKE = integer);
CREATE TYPE later;
CREATE FUNCTION later_in(cstring) RETURNS later LANGUAGE internal IMMUTABLE STRICT AS 'int4in';
CREATE FUNCTION emit_later(later) RETURNS cstring LANGUAGE internal IMMUTABLE STRICT AS 'int4out';
CREATE TYPE later (INPUT = later_in, OUTPUT = emit_later, LIKE = integer);
CREATE TYPE stub;
CREATE TABLE t (id integer PRIMARY KEY, w word, ws word[], tg tag, n num, l later);
CREATE VIEW v AS SELECT id, n FROM t;
CREATE FUNCTION twice(x num) RETURNS text LANGUAGE sql IMMUTABLE AS $$SELECT x::text || x::text$$;
COMMENT ON TYPE word IS 'a word';
COMMENT ON FUNCTION num_in(cstring) IS 'reads';
COMMENT ON FUNCTION tag_out(tag) IS 'writes';
REVOKE USAGE ON TYPE tag FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION num_out(num) FROM PUBLIC;

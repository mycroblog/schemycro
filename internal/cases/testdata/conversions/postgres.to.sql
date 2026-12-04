-- SPDX-License-Identifier: MIT
-- my_conv changes in place, and c_body, which uses it, stays. c_moved moves to my_conv while
-- old_conv goes: it is dropped before old_conv and created again, with its comment. c_def stops
-- being the default and is created again. c_gone goes, and c_new comes.
CREATE FUNCTION my_conv(integer, integer, cstring, internal, integer, boolean) RETURNS integer
  LANGUAGE c STRICT COST 2 AS '$libdir/utf8_and_iso8859_1', 'utf8_to_iso8859_1';
CREATE CONVERSION c_body FOR 'UTF8' TO 'LATIN1' FROM my_conv;
CREATE CONVERSION c_moved FOR 'UTF8' TO 'LATIN1' FROM my_conv;
CREATE CONVERSION c_def FOR 'LATIN1' TO 'UTF8' FROM iso8859_1_to_utf8;
CREATE CONVERSION c_new FOR 'LATIN2' TO 'UTF8' FROM iso8859_to_utf8;
COMMENT ON CONVERSION c_body IS 'kept';
COMMENT ON CONVERSION c_moved IS 'moved';

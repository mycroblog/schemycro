-- SPDX-License-Identifier: MIT
CREATE FUNCTION my_conv(integer, integer, cstring, internal, integer, boolean) RETURNS integer
  LANGUAGE c STRICT AS '$libdir/utf8_and_iso8859_1', 'utf8_to_iso8859_1';
CREATE FUNCTION old_conv(integer, integer, cstring, internal, integer, boolean) RETURNS integer
  LANGUAGE c STRICT AS '$libdir/utf8_and_iso8859_1', 'utf8_to_iso8859_1';
CREATE CONVERSION c_body FOR 'UTF8' TO 'LATIN1' FROM my_conv;
CREATE CONVERSION c_moved FOR 'UTF8' TO 'LATIN1' FROM old_conv;
CREATE CONVERSION c_gone FOR 'UTF8' TO 'LATIN2' FROM utf8_to_iso8859;
CREATE DEFAULT CONVERSION c_def FOR 'LATIN1' TO 'UTF8' FROM iso8859_1_to_utf8;
COMMENT ON CONVERSION c_body IS 'kept';
COMMENT ON CONVERSION c_moved IS 'moved';

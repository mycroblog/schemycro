-- SPDX-License-Identifier: MIT
-- t.b changes type under the WHEN clause of t_when; sign_of changes its result type, which
-- CREATE OR REPLACE cannot do, under the WHEN clause of t_sign; t_stamp moves to new_stamp and
-- old_stamp goes; the constraint trigger t_checked becomes not deferrable; t_gone goes and t_new
-- comes; v renames a column, so it is dropped and created, and v_insert with it. logged changes
-- its body in place, under its triggers.
CREATE TABLE log (what text);
CREATE FUNCTION logged() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN INSERT INTO log VALUES (TG_NAME || '!'); RETURN NEW; END$$;
CREATE FUNCTION new_stamp() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NEW; END$$;
CREATE FUNCTION sign_of(x integer) RETURNS bigint LANGUAGE sql IMMUTABLE AS 'SELECT sign(x)';
CREATE TABLE t (id text PRIMARY KEY, a integer, b bigint);
CREATE TRIGGER t_logged AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION logged();
CREATE TRIGGER t_when BEFORE UPDATE OF a ON t FOR EACH ROW WHEN (NEW.b > 0) EXECUTE FUNCTION logged();
CREATE TRIGGER t_sign BEFORE INSERT ON t FOR EACH ROW WHEN (sign_of(NEW.a) > 0) EXECUTE FUNCTION logged();
CREATE TRIGGER t_stamp BEFORE UPDATE ON t FOR EACH ROW EXECUTE FUNCTION new_stamp();
CREATE CONSTRAINT TRIGGER t_checked AFTER INSERT ON t NOT DEFERRABLE FOR EACH ROW EXECUTE FUNCTION logged();
CREATE TRIGGER t_new AFTER UPDATE ON t FOR EACH STATEMENT EXECUTE FUNCTION logged();
CREATE VIEW v AS SELECT id, a AS amount FROM t;
CREATE FUNCTION v_insert() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN INSERT INTO t (id, a) VALUES (NEW.id, NEW.amount); RETURN NEW; END$$;
CREATE TRIGGER v_insert INSTEAD OF INSERT ON v FOR EACH ROW EXECUTE FUNCTION v_insert();

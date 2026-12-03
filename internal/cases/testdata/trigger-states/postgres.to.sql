-- SPDX-License-Identifier: MIT
-- t_disable is disabled and t_enable enabled; t_replica fires only on replicas; t_recreated
-- changes, so it is dropped and created, and stays disabled. (A trigger on a view is always
-- enabled: PostgreSQL does not let ALTER TABLE change it.)
CREATE TABLE t (id text PRIMARY KEY, a integer);
CREATE FUNCTION noop() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NEW; END$$;
CREATE TRIGGER t_disable BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION noop();
ALTER TABLE t DISABLE TRIGGER t_disable;
CREATE TRIGGER t_enable BEFORE INSERT ON t FOR EACH ROW EXECUTE FUNCTION noop();
CREATE TRIGGER t_replica BEFORE UPDATE ON t FOR EACH ROW EXECUTE FUNCTION noop();
ALTER TABLE t ENABLE REPLICA TRIGGER t_replica;
CREATE TRIGGER t_recreated AFTER DELETE ON t FOR EACH ROW EXECUTE FUNCTION noop();
ALTER TABLE t DISABLE TRIGGER t_recreated;

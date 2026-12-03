-- SPDX-License-Identifier: MIT
-- t: gone goes; altered changes its roles and expression (ALTER POLICY); restricted loses its
-- WITH CHECK, which ALTER POLICY cannot remove; typed reads t.k, and joined owners.id, whose
-- types change; called calls mine, whose result type changes; fresh comes. plain enables and
-- forces row-level security, forced disables both.
CREATE TABLE owners (id bigint PRIMARY KEY, name text);
CREATE TABLE t (id integer PRIMARY KEY, owner text, n integer, k bigint);
CREATE FUNCTION mine(x text) RETURNS integer LANGUAGE sql STABLE AS 'SELECT CASE WHEN x = current_user THEN 1 ELSE 0 END';
CREATE TABLE plain (id integer);
CREATE TABLE forced (id integer);
ALTER TABLE t ENABLE ROW LEVEL SECURITY;
ALTER TABLE plain ENABLE ROW LEVEL SECURITY;
ALTER TABLE plain FORCE ROW LEVEL SECURITY;
CREATE POLICY altered ON t FOR SELECT TO CURRENT_USER USING (n > 1);
CREATE POLICY restricted ON t FOR UPDATE USING (true);
CREATE POLICY typed ON t FOR INSERT WITH CHECK (k > 0);
CREATE POLICY called ON t USING (mine(owner) = 1);
CREATE POLICY joined ON t AS RESTRICTIVE FOR SELECT USING (EXISTS (SELECT 1 FROM owners o WHERE o.id = t.id));
CREATE POLICY fresh ON plain USING (id > 0);

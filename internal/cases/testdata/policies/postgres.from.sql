-- SPDX-License-Identifier: MIT
CREATE TABLE owners (id integer PRIMARY KEY, name text);
CREATE TABLE t (id integer PRIMARY KEY, owner text, n integer, k integer);
CREATE FUNCTION mine(x text) RETURNS boolean LANGUAGE sql STABLE AS 'SELECT x = current_user';
CREATE TABLE plain (id integer);
CREATE TABLE forced (id integer);
ALTER TABLE t ENABLE ROW LEVEL SECURITY;
ALTER TABLE forced ENABLE ROW LEVEL SECURITY;
ALTER TABLE forced FORCE ROW LEVEL SECURITY;
CREATE POLICY gone ON t FOR DELETE USING (true);
CREATE POLICY altered ON t FOR SELECT TO PUBLIC USING (n > 0);
CREATE POLICY restricted ON t FOR UPDATE USING (true) WITH CHECK (n > 0);
CREATE POLICY typed ON t FOR INSERT WITH CHECK (k > 0);
CREATE POLICY called ON t USING (mine(owner));
CREATE POLICY joined ON t AS RESTRICTIVE FOR SELECT USING (EXISTS (SELECT 1 FROM owners o WHERE o.id = t.id));

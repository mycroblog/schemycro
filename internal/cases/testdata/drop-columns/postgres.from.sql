-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, gone text, also_gone integer CONSTRAINT t_also_gone_check CHECK (also_gone > 0));
CREATE INDEX t_gone ON t (gone);

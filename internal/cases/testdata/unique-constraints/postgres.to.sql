-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a text, b text, c text, d text UNIQUE, CONSTRAINT t_bc_key UNIQUE (c, b));

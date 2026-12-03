-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, a text CONSTRAINT t_a_key UNIQUE, b text, c text, d text, CONSTRAINT t_bc_key UNIQUE (b, c));

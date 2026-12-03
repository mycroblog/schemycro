-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, n integer CONSTRAINT t_n_check CHECK (n > 1), m integer, o integer CONSTRAINT t_o_check CHECK (o > 0));

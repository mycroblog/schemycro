-- SPDX-License-Identifier: MIT
CREATE TABLE t (id text PRIMARY KEY, n integer CONSTRAINT t_n_check CHECK (n > 0), m integer CONSTRAINT t_m_check CHECK (m > 0), o integer);

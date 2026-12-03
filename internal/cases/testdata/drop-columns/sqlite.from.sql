-- SPDX-License-Identifier: MIT
CREATE TABLE t (id TEXT PRIMARY KEY, gone TEXT, also_gone INTEGER CHECK (also_gone > 0));

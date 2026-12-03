-- SPDX-License-Identifier: MIT
CREATE TABLE gone (id TEXT, x TEXT);
CREATE TABLE added (id TEXT PRIMARY KEY);
CREATE TABLE changed (id TEXT NOT NULL, a TEXT NOT NULL, CONSTRAINT changed_pkey PRIMARY KEY (id, a));

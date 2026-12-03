-- SPDX-License-Identifier: MIT
CREATE TABLE gone (id text, x text);
CREATE TABLE added (id text PRIMARY KEY);
CREATE TABLE changed (id text NOT NULL, a text NOT NULL, CONSTRAINT changed_pkey PRIMARY KEY (id, a));

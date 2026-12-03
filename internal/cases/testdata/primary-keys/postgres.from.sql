-- SPDX-License-Identifier: MIT
CREATE TABLE gone (id text CONSTRAINT gone_pkey PRIMARY KEY, x text);
CREATE TABLE added (id text);
CREATE TABLE changed (id text NOT NULL, a text NOT NULL, CONSTRAINT changed_pkey PRIMARY KEY (id));

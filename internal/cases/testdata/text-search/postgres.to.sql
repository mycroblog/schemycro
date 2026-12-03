-- SPDX-License-Identifier: MIT
-- stem drops its stopwords, which changes docs, so t.words is computed again; plain accepts
-- words, and tags maps one more token type, so the index t_body is built again; gone and old go,
-- and fresh comes with a configuration that uses it.
CREATE TEXT SEARCH DICTIONARY stem (TEMPLATE = snowball, language = 'english');
CREATE TEXT SEARCH DICTIONARY plain (TEMPLATE = simple, accept = true);
CREATE TEXT SEARCH DICTIONARY fresh (TEMPLATE = simple);
CREATE TEXT SEARCH CONFIGURATION docs (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION docs ADD MAPPING FOR asciiword, word WITH stem;
CREATE TEXT SEARCH CONFIGURATION tags (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION tags ADD MAPPING FOR asciiword, numword WITH plain, simple;
CREATE TEXT SEARCH CONFIGURATION names (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION names ADD MAPPING FOR asciiword WITH fresh;
CREATE TABLE t (id integer PRIMARY KEY, body text,
  words tsvector GENERATED ALWAYS AS (to_tsvector('docs', body)) STORED);
CREATE INDEX t_body ON t USING gin (to_tsvector('tags', body));

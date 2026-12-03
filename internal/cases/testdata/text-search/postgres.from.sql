-- SPDX-License-Identifier: MIT
CREATE TEXT SEARCH DICTIONARY stem (TEMPLATE = snowball, language = 'english', stopwords = 'english');
CREATE TEXT SEARCH DICTIONARY plain (TEMPLATE = simple, accept = false);
CREATE TEXT SEARCH DICTIONARY gone (TEMPLATE = simple);
CREATE TEXT SEARCH CONFIGURATION docs (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION docs ADD MAPPING FOR asciiword, word WITH stem;
CREATE TEXT SEARCH CONFIGURATION tags (PARSER = default);
ALTER TEXT SEARCH CONFIGURATION tags ADD MAPPING FOR asciiword WITH plain, simple;
CREATE TEXT SEARCH CONFIGURATION old (PARSER = default);
CREATE TABLE t (id integer PRIMARY KEY, body text,
  words tsvector GENERATED ALWAYS AS (to_tsvector('docs', body)) STORED);
CREATE INDEX t_body ON t USING gin (to_tsvector('tags', body));

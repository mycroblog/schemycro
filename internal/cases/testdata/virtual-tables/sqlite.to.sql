-- SPDX-License-Identifier: MIT
-- doc_fts gets another tokenizer: it is created again and filled from doc, and doc_hits, which
-- reads it, with it. note is rebuilt for its new check, and its rows keep their rowids, which
-- note_fts indexes them by. memo goes; tag_fts comes, filled from tag, with tag's triggers.
-- label_fts comes with its content table. keep stays.
CREATE TABLE doc (id INTEGER PRIMARY KEY, title TEXT, body TEXT);
CREATE VIRTUAL TABLE doc_fts USING fts5(title, body, content='doc', content_rowid='id', tokenize='porter');
CREATE TRIGGER doc_ai AFTER INSERT ON doc BEGIN
  INSERT INTO doc_fts(rowid, title, body) VALUES (new.id, new.title, new.body);
END;
CREATE TRIGGER doc_ad AFTER DELETE ON doc BEGIN
  INSERT INTO doc_fts(doc_fts, rowid, title, body) VALUES ('delete', old.id, old.title, old.body);
END;
CREATE TRIGGER doc_au AFTER UPDATE ON doc BEGIN
  INSERT INTO doc_fts(doc_fts, rowid, title, body) VALUES ('delete', old.id, old.title, old.body);
  INSERT INTO doc_fts(rowid, title, body) VALUES (new.id, new.title, new.body);
END;
CREATE VIEW doc_hits AS SELECT rowid, title FROM doc_fts;
CREATE TABLE note (text TEXT CHECK (text <> ''));
CREATE VIRTUAL TABLE note_fts USING fts5(text, content=note);
CREATE TRIGGER note_ai AFTER INSERT ON note BEGIN
  INSERT INTO note_fts(rowid, text) VALUES (new.rowid, new.text);
END;
CREATE TRIGGER note_ad AFTER DELETE ON note BEGIN
  INSERT INTO note_fts(note_fts, rowid, text) VALUES ('delete', old.rowid, old.text);
END;
CREATE VIRTUAL TABLE keep USING fts5(a, b UNINDEXED);
CREATE TABLE tag (name TEXT);
CREATE TABLE label (name TEXT);
CREATE VIRTUAL TABLE label_fts USING fts5(name, content=label);
CREATE VIRTUAL TABLE tag_fts USING fts5(name, content=tag);
CREATE TRIGGER tag_ai AFTER INSERT ON tag BEGIN
  INSERT INTO tag_fts(rowid, name) VALUES (new.rowid, new.name);
END;

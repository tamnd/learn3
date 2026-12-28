-- One row for each text. The order of the places is the order of the candidates: the newest text of a person first, and the start of the books first. A text from the books has a negative place.
CREATE TABLE search_doc (
  place  {{id}},
  kind   TEXT NOT NULL,
  name   TEXT NOT NULL,
  lang   TEXT NOT NULL,
  -- The people who can read it. The author is zero for the books.
  author {{int}} NOT NULL,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL,
  body   TEXT NOT NULL,
  -- The words for the index, see words.go.
  words  TEXT NOT NULL
) {{strict}};
CREATE INDEX search_doc_name ON search_doc (kind, name);
CREATE INDEX search_doc_author ON search_doc (author) WHERE author <> 0;

-- The words are already small letters without accents, so the index only cuts them at the spaces.
CREATE VIRTUAL TABLE search_word USING fts5 (words, content='search_doc', content_rowid='place', tokenize='ascii', columnsize=0);
-- Without this, the words of a deleted text stay in the file for some time.
INSERT INTO search_word (search_word, rank) VALUES ('secure-delete', 1);
CREATE TRIGGER search_doc_new AFTER INSERT ON search_doc BEGIN
  INSERT INTO search_word (rowid, words) VALUES (new.place, new.words);
END;
CREATE TRIGGER search_doc_gone AFTER DELETE ON search_doc BEGIN
  INSERT INTO search_word (search_word, rowid, words) VALUES ('delete', old.place, old.words);
END;

-- The kinds of texts of people that are in the index, and the version of their words.
CREATE TABLE search_kind (
  kind    TEXT PRIMARY KEY,
  version {{int}} NOT NULL
) {{strict}};

-- The editions of the books in the index. A new one is written next to the one that people search.
CREATE TABLE search_build (
  id      {{id}},
  subject TEXT NOT NULL,
  edition TEXT NOT NULL,
  version {{int}} NOT NULL,
  -- The section for the next step, and the number of texts so far.
  at      {{int}} NOT NULL,
  n       {{int}} NOT NULL,
  live    {{int}} NOT NULL
) {{strict}};

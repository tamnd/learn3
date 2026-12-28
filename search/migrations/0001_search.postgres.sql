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
  words  TEXT NOT NULL,
  found  TSVECTOR NOT NULL
) {{strict}};
CREATE INDEX search_doc_name ON search_doc (kind, name);
CREATE INDEX search_doc_author ON search_doc (author) WHERE author <> 0;
-- New words wait in a list, and each search reads the whole list. So it must be short (the number is in kB).
CREATE INDEX search_doc_found ON search_doc USING GIN (found) WITH (gin_pending_list_limit = 256);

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

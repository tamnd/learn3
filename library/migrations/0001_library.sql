-- One edition of the content of a subject. The state is 0 for an edition that is not complete, 1 for the one before, and 2 for the one that people read.
CREATE TABLE library_edition (
  id      {{id}},
  subject TEXT NOT NULL,
  edition TEXT NOT NULL,
  state   {{int}} NOT NULL,
  added   {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX library_edition_current ON library_edition (subject) WHERE state = 2;

-- The content of a file, compressed. Two editions with the same text share the row.
CREATE TABLE library_data (
  hash TEXT PRIMARY KEY,
  data {{bytes}} NOT NULL
) {{strict}};

-- The files of an edition: the tables, the texts of sections and answers as HTML for the page, and the figures. The names are the names in the pack.
CREATE TABLE library_file (
  edition {{int}} NOT NULL,
  name    TEXT NOT NULL,
  hash    TEXT NOT NULL,
  PRIMARY KEY (edition, name)
) {{strict}};
CREATE INDEX library_file_hash ON library_file (hash);

-- Statements, exercises, figures and equations. The place is the order in the book, and the data is the entry of the pack as JSON.
CREATE TABLE library_item (
  edition {{int}} NOT NULL,
  label   TEXT NOT NULL,
  section TEXT NOT NULL,
  place   {{int}} NOT NULL,
  data    TEXT NOT NULL,
  PRIMARY KEY (edition, label)
) {{strict}};
CREATE INDEX library_item_section ON library_item (edition, section, place);

-- One row says that an item names another item, or a concept as "concept:rank". Trains is 1 when the item is an exercise for this concept.
CREATE TABLE library_use (
  edition {{int}} NOT NULL,
  name    TEXT NOT NULL,
  label   TEXT NOT NULL,
  trains  {{int}} NOT NULL,
  PRIMARY KEY (edition, name, label)
) {{strict}};

-- The new name of each name that an edition changed. The rows stay for all later editions. The kind is label, section or concept.
CREATE TABLE library_moved (
  subject  TEXT NOT NULL,
  kind     TEXT NOT NULL,
  name     TEXT NOT NULL,
  new_name TEXT NOT NULL,
  PRIMARY KEY (subject, kind, name)
) {{strict}};

-- The names that are no longer in the content and have no new name. The title and the edition are what a reader of an old post still sees.
CREATE TABLE library_gone (
  subject TEXT NOT NULL,
  kind    TEXT NOT NULL,
  name    TEXT NOT NULL,
  title   TEXT NOT NULL,
  edition TEXT NOT NULL,
  PRIMARY KEY (subject, kind, name)
) {{strict}};

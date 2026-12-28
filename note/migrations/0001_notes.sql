CREATE TABLE note_note (
  id      {{id}},
  author  {{int}} NOT NULL,
  aud     {{int}} NOT NULL,
  aud_id  {{int}} NOT NULL,
  kind    TEXT NOT NULL,
  slug    TEXT NOT NULL,
  title   TEXT NOT NULL,
  body    TEXT NOT NULL,
  html    TEXT NOT NULL,
  html_v  {{int}} NOT NULL,
  start   TEXT NOT NULL,
  version {{int}} NOT NULL,
  pinned  {{int}} NOT NULL,
  -- A new id at each save. It has the time, and no two notes have the same one, so a list can go on from it.
  saved   {{int}} NOT NULL,
  deleted {{int}} NOT NULL
) {{strict}};
CREATE INDEX note_note_saved ON note_note (author, saved);
CREATE INDEX note_note_deleted ON note_note (deleted) WHERE deleted > 0;

-- All names that a note had, so a link with an old title still works.
CREATE TABLE note_name (
  author {{int}} NOT NULL,
  name   TEXT NOT NULL,
  note   {{int}} NOT NULL,
  PRIMARY KEY (author, name)
) {{strict}};
CREATE INDEX note_name_note ON note_name (note);

-- The names in the text of a note. A name can have no note yet.
CREATE TABLE note_link (
  author {{int}} NOT NULL,
  name   TEXT NOT NULL,
  note   {{int}} NOT NULL,
  PRIMARY KEY (note, name)
) {{strict}};
CREATE INDEX note_link_name ON note_link (author, name);

CREATE TABLE note_version (
  note  {{int}} NOT NULL,
  n     {{int}} NOT NULL,
  title TEXT NOT NULL,
  body  TEXT NOT NULL,
  at    {{int}} NOT NULL,
  PRIMARY KEY (note, n)
) {{strict}};

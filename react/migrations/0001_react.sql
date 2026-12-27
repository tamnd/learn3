CREATE TABLE react_mark (
  id     {{id}},
  object TEXT NOT NULL,
  author {{int}} NOT NULL,
  person {{int}} NOT NULL,
  what   TEXT NOT NULL
) {{strict}};
CREATE UNIQUE INDEX react_mark_object ON react_mark (object, person, what);
CREATE INDEX react_mark_time ON react_mark (object, id);
CREATE INDEX react_mark_person ON react_mark (person);
CREATE INDEX react_mark_author ON react_mark (author);

CREATE TABLE react_count (
  object TEXT NOT NULL,
  what   TEXT NOT NULL,
  n      {{int}} NOT NULL,
  PRIMARY KEY (object, what)
) {{strict}};

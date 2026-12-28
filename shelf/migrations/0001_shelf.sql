CREATE TABLE shelf_entry (
  id     {{id}},
  -- the channel that the shelf is
  shelf  {{int}} NOT NULL,
  -- the group of the channel, because the notes of a person who leaves it go away
  grp    {{int}} NOT NULL,
  -- a note or an article, as "note:…"
  thing  TEXT NOT NULL,
  -- who put it there
  person {{int}} NOT NULL,
  UNIQUE (shelf, thing)
) {{strict}};
CREATE INDEX shelf_entry_shelf ON shelf_entry (shelf, id);
CREATE INDEX shelf_entry_thing ON shelf_entry (thing);
CREATE INDEX shelf_entry_person ON shelf_entry (person, id);

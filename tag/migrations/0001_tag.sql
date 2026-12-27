-- One row says that a thing points to another thing: a post to a tag, a concept or a theorem. The table is an index, and the events of the things fill it.
CREATE TABLE tag_use (
  kind   TEXT NOT NULL,
  name   TEXT NOT NULL,
  thing  TEXT NOT NULL,
  object {{int}} NOT NULL,
  author {{int}} NOT NULL,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL,
  PRIMARY KEY (kind, name, thing, object)
) {{strict}};
CREATE INDEX tag_use_object ON tag_use (object);
CREATE INDEX tag_use_author ON tag_use (author);
CREATE INDEX tag_use_recent ON tag_use (object) WHERE aud = 2 AND kind = 'tag';

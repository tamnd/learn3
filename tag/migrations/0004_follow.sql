-- Who wants to hear of new texts with a tag or about a concept.
CREATE TABLE tag_follow (
  person {{int}} NOT NULL,
  kind   TEXT NOT NULL,
  name   TEXT NOT NULL,
  since  {{int}} NOT NULL,
  PRIMARY KEY (person, kind, name)
) {{strict}};
CREATE INDEX tag_follow_name ON tag_follow (kind, name);

-- The people who said that they come to a meeting. A row can stay after a person left the group, and then nobody sees it.
CREATE TABLE meet_come (
  meeting {{int}} NOT NULL,
  person  {{int}} NOT NULL,
  PRIMARY KEY (meeting, person)
) {{strict}};
CREATE INDEX meet_come_person ON meet_come (person);

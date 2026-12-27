CREATE TABLE list_list (
  id     {{id}},
  author {{int}} NOT NULL,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL,
  name   TEXT NOT NULL,
  about  TEXT NOT NULL
) {{strict}};
CREATE INDEX list_list_author ON list_list (author, id);

-- A row with gone = 1 is a person who left the list, and whom the owner cannot add again.
CREATE TABLE list_member (
  list   {{int}} NOT NULL,
  person {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  gone   {{int}} NOT NULL,
  PRIMARY KEY (list, person)
) {{strict}};
CREATE INDEX list_member_person ON list_member (person, list);

CREATE TABLE list_follow (
  person {{int}} NOT NULL,
  list   {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  PRIMARY KEY (person, list)
) {{strict}};
CREATE INDEX list_follow_list ON list_follow (list);

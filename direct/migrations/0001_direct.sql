CREATE TABLE direct_space (
  id     {{id}},
  -- the sorted ids of the people, so that the same people have one conversation. It becomes the own id when a person goes away for ever
  people TEXT NOT NULL UNIQUE,
  -- two people, and none of them can leave
  pair   {{int}} NOT NULL,
  author {{int}} NOT NULL,
  -- the newest message, or zero
  last   {{int}} NOT NULL
) {{strict}};
CREATE INDEX direct_space_author ON direct_space (author, id);

CREATE TABLE direct_member (
  space  {{int}} NOT NULL,
  person {{int}} NOT NULL,
  -- in, asked or refused
  state  TEXT NOT NULL,
  -- the person sees only messages with a larger id
  since  {{int}} NOT NULL,
  -- the newest message that the person read
  seen   {{int}} NOT NULL,
  PRIMARY KEY (space, person)
) {{strict}};
CREATE INDEX direct_member_person ON direct_member (person, space);

-- Who can write to a person without a request. A person who chose nothing has no row.
CREATE TABLE direct_rule (
  person {{int}} NOT NULL PRIMARY KEY,
  who    TEXT NOT NULL
) {{strict}};

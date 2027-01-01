-- The section of the library that a message is about. A person who did not read it sees the message covered. It is empty for all other messages.
ALTER TABLE chat_message ADD COLUMN section TEXT NOT NULL DEFAULT '';
-- The people who switched the cover off in a space.
CREATE TABLE chat_open (
  person {{int}} NOT NULL,
  space  {{int}} NOT NULL,
  PRIMARY KEY (person, space)
) {{strict}};
CREATE INDEX chat_open_space ON chat_open (space);

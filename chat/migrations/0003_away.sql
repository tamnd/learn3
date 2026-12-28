-- The people who do not show when they are in a chat and when they write.
CREATE TABLE chat_away (
  person {{int}} NOT NULL PRIMARY KEY
) {{strict}};

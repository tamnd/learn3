-- A card that a person shares with a link. The card is a copy, so a change of the note or of the progress does not change it.
CREATE TABLE share_link (
  id     {{id}},
  author {{int}} NOT NULL,
  -- the hash of the secret in the address. The secret itself is not stored
  hash   TEXT NOT NULL UNIQUE,
  card   TEXT NOT NULL,
  -- 1 when a moderator closed it
  closed {{int}} NOT NULL
) {{strict}};
CREATE INDEX share_link_author ON share_link (author, id);

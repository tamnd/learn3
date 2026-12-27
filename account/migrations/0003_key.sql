CREATE TABLE account_key (
  id     {{id}},
  key    TEXT NOT NULL UNIQUE,
  person {{int}} NOT NULL,
  name   TEXT NOT NULL,
  data   TEXT NOT NULL,
  made   {{int}} NOT NULL,
  seen   {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_key_person ON account_key (person);

CREATE TABLE account_challenge (
  challenge TEXT PRIMARY KEY,
  person    {{int}} NOT NULL,
  data      TEXT NOT NULL,
  ends      {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_challenge_ends ON account_challenge (ends);

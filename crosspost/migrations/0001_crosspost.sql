-- An account of a person on another network. "secret" is the key for it, encrypted with the key of the server. "problem" is not empty when the network refused the key.
CREATE TABLE crosspost_account (
  person  {{int}} NOT NULL,
  network TEXT NOT NULL,
  host    TEXT NOT NULL,
  name    TEXT NOT NULL,
  secret  TEXT NOT NULL,
  made    {{int}} NOT NULL,
  problem TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (person, network)
) {{strict}};

-- This site as a program on a server of Mastodon. "back" is the address to which that server sends people back.
CREATE TABLE crosspost_app (
  host   TEXT PRIMARY KEY,
  back   TEXT NOT NULL,
  client TEXT NOT NULL,
  secret TEXT NOT NULL
) {{strict}};

-- A person who went to a server of Mastodon to allow this site something. "hash" is of the word that comes back with them.
CREATE TABLE crosspost_ask (
  hash   TEXT PRIMARY KEY,
  person {{int}} NOT NULL,
  host   TEXT NOT NULL,
  proof  TEXT NOT NULL,
  ends   {{int}} NOT NULL
) {{strict}};
CREATE INDEX crosspost_ask_person ON crosspost_ask (person);

-- A thing that goes to another network. "look" is the time of the next try, or 0 when there is none. "url" is the address of the post there.
CREATE TABLE crosspost_post (
  id      {{id}},
  person  {{int}} NOT NULL,
  network TEXT NOT NULL,
  thing   TEXT NOT NULL,
  url     TEXT NOT NULL DEFAULT '',
  problem TEXT NOT NULL DEFAULT '',
  tries   {{int}} NOT NULL DEFAULT 0,
  look    {{int}} NOT NULL
) {{strict}};
CREATE INDEX crosspost_post_person ON crosspost_post (person, id);
CREATE INDEX crosspost_post_look ON crosspost_post (look);

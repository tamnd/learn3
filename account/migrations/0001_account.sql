CREATE TABLE account_user (
  id       {{id}},
  handle   TEXT NOT NULL UNIQUE,
  name     TEXT NOT NULL,
  bio      TEXT NOT NULL,
  html     TEXT NOT NULL,
  picture  TEXT NOT NULL,
  lang     TEXT NOT NULL,
  role     {{int}} NOT NULL,
  approves {{int}} NOT NULL,
  password TEXT NOT NULL,
  made     {{int}} NOT NULL,
  leaves   {{int}} NOT NULL,
  closed   TEXT NOT NULL
) {{strict}};
CREATE INDEX account_user_leaves ON account_user (leaves) WHERE leaves > 0;

CREATE TABLE account_handle (
  handle TEXT PRIMARY KEY,
  person {{int}} NOT NULL,
  until  {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_handle_person ON account_handle (person);

CREATE TABLE account_session (
  id     {{id}},
  hash   TEXT NOT NULL UNIQUE,
  person {{int}} NOT NULL,
  device TEXT NOT NULL,
  made   {{int}} NOT NULL,
  seen   {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_session_person ON account_session (person);
CREATE INDEX account_session_seen ON account_session (seen);

CREATE TABLE account_follow (
  follower {{int}} NOT NULL,
  person   {{int}} NOT NULL,
  accepted {{int}} NOT NULL,
  at       {{int}} NOT NULL,
  PRIMARY KEY (follower, person)
) {{strict}};
CREATE INDEX account_follow_person ON account_follow (person, accepted, at);

CREATE TABLE account_block (
  author {{int}} NOT NULL,
  person {{int}} NOT NULL,
  kind   {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  PRIMARY KEY (author, person)
) {{strict}};
CREATE INDEX account_block_person ON account_block (person, kind);

CREATE TABLE account_invite (
  code   TEXT PRIMARY KEY,
  author {{int}} NOT NULL,
  uses   {{int}} NOT NULL,
  made   {{int}} NOT NULL,
  ends   {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_invite_author ON account_invite (author, made);

CREATE TABLE account_token (
  id     {{id}},
  hash   TEXT NOT NULL UNIQUE,
  person {{int}} NOT NULL,
  name   TEXT NOT NULL,
  scopes TEXT NOT NULL,
  made   {{int}} NOT NULL,
  seen   {{int}} NOT NULL,
  ends   {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_token_person ON account_token (person);

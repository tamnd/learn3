CREATE TABLE post_post (
  id            {{id}},
  author        {{int}} NOT NULL,
  aud           {{int}} NOT NULL,
  aud_id        {{int}} NOT NULL,
  body          TEXT NOT NULL,
  html          TEXT NOT NULL,
  html_v        {{int}} NOT NULL,
  about         TEXT NOT NULL,
  quote         {{int}} NOT NULL,
  quote_version {{int}} NOT NULL,
  reply_to      {{int}} NOT NULL,
  root          {{int}} NOT NULL,
  lang          TEXT NOT NULL,
  replies       {{int}} NOT NULL,
  version       {{int}} NOT NULL,
  edited        {{int}} NOT NULL,
  deleted       {{int}} NOT NULL
) {{strict}};
CREATE INDEX post_post_author ON post_post (author, root, id, aud, aud_id);
CREATE INDEX post_post_public ON post_post (id) WHERE aud = 2 AND root = 0 AND deleted = 0;
CREATE INDEX post_post_root ON post_post (root, id) WHERE root > 0;

CREATE TABLE post_version (
  post   {{int}} NOT NULL,
  n      {{int}} NOT NULL,
  body   TEXT NOT NULL,
  html   TEXT NOT NULL,
  html_v {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  PRIMARY KEY (post, n)
) {{strict}};

CREATE TABLE post_seen (
  person {{id}},
  seen   {{int}} NOT NULL,
  was    {{int}} NOT NULL,
  at     {{int}} NOT NULL
) {{strict}};

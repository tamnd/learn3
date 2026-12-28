CREATE TABLE discuss_thread (
  id         {{id}},
  author     {{int}} NOT NULL,
  aud        {{int}} NOT NULL,
  aud_id     {{int}} NOT NULL,
  kind       TEXT NOT NULL,
  about      TEXT NOT NULL,
  title      TEXT NOT NULL,
  body       TEXT NOT NULL,
  tried      TEXT NOT NULL,
  html       TEXT NOT NULL,
  tried_html TEXT NOT NULL,
  html_v     {{int}} NOT NULL,
  lang       TEXT NOT NULL,
  marked     {{int}} NOT NULL,
  answers    {{int}} NOT NULL,
  active     {{int}} NOT NULL,
  version    {{int}} NOT NULL,
  edited     {{int}} NOT NULL,
  hidden     {{int}} NOT NULL,
  deleted    {{int}} NOT NULL
) {{strict}};
CREATE INDEX discuss_thread_active ON discuss_thread (kind, active);
CREATE INDEX discuss_thread_about ON discuss_thread (about, active) WHERE about <> '';
CREATE INDEX discuss_thread_author ON discuss_thread (author, active);

-- An answer has no reply_to. A reply has the id of its answer there.
CREATE TABLE discuss_comment (
  id       {{id}},
  thread   {{int}} NOT NULL,
  reply_to {{int}} NOT NULL,
  author   {{int}} NOT NULL,
  gives    TEXT NOT NULL,
  body     TEXT NOT NULL,
  html     TEXT NOT NULL,
  html_v   {{int}} NOT NULL,
  lang     TEXT NOT NULL,
  version  {{int}} NOT NULL,
  edited   {{int}} NOT NULL,
  hidden   {{int}} NOT NULL,
  deleted  {{int}} NOT NULL
) {{strict}};
CREATE INDEX discuss_comment_thread ON discuss_comment (thread, reply_to, id);
CREATE INDEX discuss_comment_author ON discuss_comment (author, id);

-- The old texts of questions and of comments.
CREATE TABLE discuss_version (
  thing {{int}} NOT NULL,
  n     {{int}} NOT NULL,
  title TEXT NOT NULL,
  body  TEXT NOT NULL,
  tried TEXT NOT NULL,
  at    {{int}} NOT NULL,
  PRIMARY KEY (thing, n)
) {{strict}};

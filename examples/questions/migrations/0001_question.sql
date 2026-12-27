CREATE TABLE question (
  id     {{id}},
  author {{int}} NOT NULL,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL,
  about  TEXT NOT NULL,
  text   TEXT NOT NULL,
  html   TEXT NOT NULL,
  at     {{int}} NOT NULL
) {{strict}};
CREATE INDEX question_about ON question (about, id);

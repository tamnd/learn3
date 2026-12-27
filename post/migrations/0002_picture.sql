CREATE TABLE post_picture (
  post    {{int}} NOT NULL,
  n       {{int}} NOT NULL,
  picture {{int}} NOT NULL,
  alt     TEXT NOT NULL,
  PRIMARY KEY (post, n)
) {{strict}};

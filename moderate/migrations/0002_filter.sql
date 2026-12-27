ALTER TABLE moderate_report ADD COLUMN rule TEXT NOT NULL DEFAULT '';

CREATE TABLE moderate_site (
  host      TEXT PRIMARY KEY,
  moderator {{int}} NOT NULL,
  at        {{int}} NOT NULL
) {{strict}};

CREATE TABLE moderate_text (
  object TEXT PRIMARY KEY,
  hash   TEXT NOT NULL,
  author {{int}} NOT NULL,
  at     {{int}} NOT NULL
) {{strict}};
CREATE INDEX moderate_text_hash ON moderate_text (hash, at);
CREATE INDEX moderate_text_author ON moderate_text (author);
CREATE INDEX moderate_text_at ON moderate_text (at);

-- The texts of a message before its author changed them.
CREATE TABLE chat_version (
  message {{int}} NOT NULL,
  n       {{int}} NOT NULL,
  body    TEXT NOT NULL,
  html    TEXT NOT NULL,
  html_v  {{int}} NOT NULL,
  at      {{int}} NOT NULL,
  PRIMARY KEY (message, n)
) {{strict}};

-- The topic that got all messages of this one. It counts only while this topic is empty.
ALTER TABLE chat_topic ADD COLUMN moved {{int}} NOT NULL DEFAULT 0;

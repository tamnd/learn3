-- Who can read a space. Each message has its space, so a channel that closes changes one row and not all its messages.
CREATE TABLE chat_space (
  id     {{id}},
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL
) {{strict}};

CREATE TABLE chat_topic (
  id       {{id}},
  space    {{int}} NOT NULL,
  -- who started it, 0 when this person is not here any more
  author   {{int}} NOT NULL,
  -- empty for a topic that has a reference or a day
  name     TEXT NOT NULL,
  about    TEXT NOT NULL,
  day      TEXT NOT NULL,
  -- the name in small letters, the reference or the day. A space has one topic for each
  mark     TEXT NOT NULL,
  -- the number of messages, without the deleted ones, and the newest one
  messages {{int}} NOT NULL,
  last     {{int}} NOT NULL,
  resolved {{int}} NOT NULL,
  UNIQUE (space, mark)
) {{strict}};
CREATE INDEX chat_topic_order ON chat_topic (space, last);

CREATE TABLE chat_message (
  id      {{id}},
  space   {{int}} NOT NULL,
  topic   {{int}} NOT NULL,
  author  {{int}} NOT NULL,
  -- the message that this one answers, or 0
  reply   {{int}} NOT NULL,
  body    TEXT NOT NULL,
  html    TEXT NOT NULL,
  html_v  {{int}} NOT NULL,
  -- the client makes it, so a message that is sent two times is there one time
  nonce   TEXT NOT NULL,
  version {{int}} NOT NULL,
  edited  {{int}} NOT NULL,
  deleted {{int}} NOT NULL,
  UNIQUE (author, nonce)
) {{strict}};
CREATE INDEX chat_message_topic ON chat_message (topic, id);
CREATE INDEX chat_message_space ON chat_message (space, id);
CREATE INDEX chat_message_reply ON chat_message (reply) WHERE reply > 0;

-- The last message that a person read in a topic.
CREATE TABLE chat_read (
  person {{int}} NOT NULL,
  topic  {{int}} NOT NULL,
  last   {{int}} NOT NULL,
  PRIMARY KEY (person, topic)
) {{strict}};
CREATE INDEX chat_read_topic ON chat_read (topic);

-- One row says that something happened to a person: an answer to their question, or a new follower. The page joins rows that belong together when it reads them.
CREATE TABLE notify_item (
  id      {{id}},
  person  {{int}} NOT NULL,
  what    TEXT NOT NULL,
  about   TEXT NOT NULL,
  object  TEXT NOT NULL,
  actor   {{int}} NOT NULL,
  more    TEXT NOT NULL,
  once    TEXT NOT NULL,
  at      {{int}} NOT NULL,
  shown   {{int}} NOT NULL,
  seen    {{int}} NOT NULL,
  mail    {{int}} NOT NULL
) {{strict}};
-- The same thing is there one time, also when its event comes two times.
CREATE UNIQUE INDEX notify_item_once ON notify_item (person, once);
CREATE INDEX notify_item_page ON notify_item (person, id);
CREATE INDEX notify_item_new ON notify_item (person) WHERE seen = 0 AND shown = 1;
-- The letters that wait: 1 for the next digest, 2 for a letter soon.
CREATE INDEX notify_item_mail ON notify_item (person) WHERE mail > 0;
CREATE INDEX notify_item_object ON notify_item (object);
CREATE INDEX notify_item_about ON notify_item (about);
CREATE INDEX notify_item_actor ON notify_item (actor);

-- What a person chose. A person without a row has the usual settings.
CREATE TABLE notify_person (
  person     {{id}},
  letters    TEXT NOT NULL,
  quiet_from {{int}} NOT NULL,
  quiet_to   {{int}} NOT NULL,
  zone       TEXT NOT NULL,
  lang       TEXT NOT NULL,
  stop       TEXT NOT NULL
) {{strict}};
CREATE UNIQUE INDEX notify_person_stop ON notify_person (stop) WHERE stop <> '';

CREATE TABLE notify_channel (
  person {{int}} NOT NULL,
  topic  TEXT NOT NULL,
  page   {{int}} NOT NULL,
  mail   TEXT NOT NULL,
  PRIMARY KEY (person, topic)
) {{strict}};

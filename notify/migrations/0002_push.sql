-- 1 when the row waits to go to the devices of the person.
ALTER TABLE notify_item ADD COLUMN push {{int}} NOT NULL DEFAULT 0;
CREATE INDEX notify_item_push ON notify_item (person) WHERE push = 1;

ALTER TABLE notify_channel ADD COLUMN push {{int}} NOT NULL DEFAULT 0;
UPDATE notify_channel SET push = 1 WHERE topic IN ('replies', 'checks', 'moderation');

-- A browser that gets push messages. It is bound to the session where the person agreed, and it gets nothing when this session is over.
CREATE TABLE notify_device (
  id       {{id}},
  person   {{int}} NOT NULL,
  session  {{int}} NOT NULL,
  endpoint TEXT NOT NULL,
  p256dh   TEXT NOT NULL,
  auth     TEXT NOT NULL,
  at       {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX notify_device_endpoint ON notify_device (endpoint);
CREATE UNIQUE INDEX notify_device_session ON notify_device (session);
CREATE INDEX notify_device_person ON notify_device (person);

-- The key of the site for Web Push, in one row with the id 1. The browsers take no message with another key.
CREATE TABLE notify_key (
  id     {{id}},
  secret TEXT NOT NULL
) {{strict}};

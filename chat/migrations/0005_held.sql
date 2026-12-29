-- A moderator of the site hid the message. Only its author reads it then. A row of an older message has 0.
ALTER TABLE chat_message ADD COLUMN held {{int}} NOT NULL DEFAULT 0;

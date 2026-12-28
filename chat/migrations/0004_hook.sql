-- The webhooks. Each one is a secret address where a program writes messages to a channel. The row of one that was deleted stays, because its messages show its name.
CREATE TABLE chat_hook (
  id {{id}}, -- also the author of its messages
  space {{int}} NOT NULL,
  name TEXT NOT NULL,
  maker {{int}} NOT NULL, -- the person who made it, or 0 when the account was deleted
  used {{int}} NOT NULL, -- the time of its newest message
  ended {{int}} NOT NULL
) {{strict}};
CREATE INDEX chat_hook_space ON chat_hook (space);
CREATE INDEX chat_hook_maker ON chat_hook (maker);

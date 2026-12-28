-- The channel of a group that a post is in. It is zero for a post of a person.
ALTER TABLE post_post ADD COLUMN channel {{int}} NOT NULL DEFAULT 0;
CREATE INDEX post_post_channel ON post_post (channel, root, id) WHERE channel > 0;
CREATE INDEX post_post_news ON post_post (aud_id, id) WHERE channel > 0 AND root = 0;

-- The timelines of people leave the posts of channels out, so the index has the channel too.
DROP INDEX post_post_author;
CREATE INDEX post_post_author ON post_post (author, root, id, aud, aud_id, channel);

-- Who can read a channel now. A new post compares it with what its author saw. It is empty for a deleted channel.
CREATE TABLE post_channel (
  id     {{int}} PRIMARY KEY,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL
) {{strict}};

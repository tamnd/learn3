-- What a post is: empty for a text, understood or finished.
ALTER TABLE post_post ADD COLUMN kind TEXT NOT NULL DEFAULT '';

-- The numbers of a finished chapter or book on the day of the post, as JSON.
ALTER TABLE post_post ADD COLUMN facts TEXT NOT NULL DEFAULT '';

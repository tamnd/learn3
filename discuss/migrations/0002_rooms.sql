-- The comments under a thing, and the talk of a prompt in it. Place is the number of the prompt, and zero for the comments. Nobody is the author of such a row.
ALTER TABLE discuss_thread ADD COLUMN place {{int}} NOT NULL DEFAULT 0;
ALTER TABLE discuss_thread ADD COLUMN closed {{int}} NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX discuss_thread_room ON discuss_thread (about, place) WHERE kind <> 'question';

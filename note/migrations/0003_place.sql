-- The thing that a note is about, as "stmt:math/thm:rank-nullity", and the words in its text as JSON. Both are empty for other notes.
ALTER TABLE note_note ADD COLUMN about TEXT NOT NULL DEFAULT '';
ALTER TABLE note_note ADD COLUMN place TEXT NOT NULL DEFAULT '';
CREATE INDEX note_note_about ON note_note (author, about) WHERE about <> '';

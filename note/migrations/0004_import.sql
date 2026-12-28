-- The time when a note from a file was made, when it is not the time of its id.
ALTER TABLE note_note ADD COLUMN made {{int}} NOT NULL DEFAULT 0;
-- The lines at the top of the file of a note that another program needs. They go out with the note again.
ALTER TABLE note_note ADD COLUMN front TEXT NOT NULL DEFAULT '';

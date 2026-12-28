-- A moderator closed the links of this note. The author still has it.
ALTER TABLE note_note ADD COLUMN closed {{int}} NOT NULL DEFAULT 0;

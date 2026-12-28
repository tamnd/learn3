-- When the thing came to its readers, as an id. For most things it is the id of the thing, and an article can be a draft for a long time before. The order of a list with things of more than one kind comes from it.
ALTER TABLE tag_use ADD COLUMN at {{int}} NOT NULL DEFAULT 0;
UPDATE tag_use SET at = object;

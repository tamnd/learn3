-- The posts about a theorem can use its old names, so its page looks from the new name to the old ones.
CREATE INDEX library_moved_new ON library_moved (subject, kind, new_name);

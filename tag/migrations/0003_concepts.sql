-- For the list of the concepts that people wrote about, as tag_use_recent is for the free tags.
CREATE INDEX tag_use_concepts ON tag_use (object) WHERE aud = 2 AND kind = 'concept';

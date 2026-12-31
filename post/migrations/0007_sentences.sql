-- What a person understood, for the page of the person.
CREATE INDEX post_post_understood ON post_post (author, id) WHERE kind = 'understood' AND root = 0;

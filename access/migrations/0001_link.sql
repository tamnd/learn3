CREATE TABLE access_link (
	hash   TEXT PRIMARY KEY,
	object TEXT NOT NULL,
	author {{int}} NOT NULL,
	made   {{int}} NOT NULL,
	ends   {{int}} NOT NULL
) {{strict}};
CREATE INDEX access_link_object ON access_link (object);
CREATE INDEX access_link_author ON access_link (author);

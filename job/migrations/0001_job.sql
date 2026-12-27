CREATE TABLE job (
	name   TEXT PRIMARY KEY,
	next   {{int}} NOT NULL,
	until  {{int}} NOT NULL,
	last   {{int}} NOT NULL,
	tries  {{int}} NOT NULL,
	error  TEXT NOT NULL
) {{strict}};

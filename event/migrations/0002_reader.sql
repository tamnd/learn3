CREATE TABLE event_reader (
	name   TEXT PRIMARY KEY,
	xid    {{int}} NOT NULL,
	seq    {{int}} NOT NULL,
	tries  {{int}} NOT NULL,
	holder TEXT NOT NULL,
	until  {{int}} NOT NULL
) {{strict}};
CREATE TABLE event_failed (
	reader TEXT NOT NULL,
	seq    {{int}} NOT NULL,
	error  TEXT NOT NULL,
	at     {{int}} NOT NULL,
	PRIMARY KEY (reader, seq)
) {{strict}};

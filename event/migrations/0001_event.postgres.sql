CREATE TABLE event (
	seq    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
	xid    {{int}} NOT NULL DEFAULT (pg_current_xact_id()::text::bigint),
	kind   TEXT NOT NULL,
	actor  {{int}} NOT NULL,
	object TEXT NOT NULL,
	about  TEXT NOT NULL,
	author {{int}} NOT NULL,
	aud    {{int}} NOT NULL,
	aud_id {{int}} NOT NULL,
	at     {{int}} NOT NULL,
	data   TEXT NOT NULL
) {{strict}};
CREATE INDEX event_at ON event (at);
CREATE INDEX event_order ON event (xid, seq);

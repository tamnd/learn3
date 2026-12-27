CREATE TABLE once_answer (
	person {{int}} NOT NULL,
	name   TEXT NOT NULL,
	print  {{bytes}} NOT NULL,
	answer {{bytes}},
	at     {{int}} NOT NULL,
	PRIMARY KEY (person, name)
) {{strict}};
CREATE INDEX once_answer_at ON once_answer (at);

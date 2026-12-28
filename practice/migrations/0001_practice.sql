-- A try at an exercise. It is private, so it has no audience.
CREATE TABLE practice_attempt (
  id       {{id}},
  person   {{int}} NOT NULL,
  exercise TEXT NOT NULL,
  body     TEXT NOT NULL,
  version  {{int}} NOT NULL,
  hint     {{int}} NOT NULL,
  paper    {{int}} NOT NULL,
  looked   {{int}} NOT NULL,
  verdict  TEXT NOT NULL,
  -- The work is finished: the text does not change any more, and the solution is open.
  finished {{int}} NOT NULL,
  ended    {{int}} NOT NULL
) {{strict}};
CREATE INDEX practice_attempt_exercise ON practice_attempt (person, exercise, id);
CREATE INDEX practice_attempt_person ON practice_attempt (person, id);
-- A person works on an exercise once at a time.
CREATE UNIQUE INDEX practice_attempt_open ON practice_attempt (person, exercise) WHERE ended = 0;

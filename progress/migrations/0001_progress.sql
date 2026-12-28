-- The sections that a person read. It is private, so it has no audience.
CREATE TABLE progress_read (
  person  {{int}} NOT NULL,
  section TEXT NOT NULL,
  at      {{int}} NOT NULL,
  PRIMARY KEY (person, section)
) {{strict}};

-- What shows that a person knows a concept. These are only facts: the state of a concept comes from them each time, so a new rule needs no change here.
CREATE TABLE progress_evidence (
  id      {{id}},
  person  {{int}} NOT NULL,
  concept TEXT NOT NULL,
  -- read, said, exercise or card
  kind    TEXT NOT NULL,
  -- where it comes from: the section, the concept itself, the attempt or the card
  source  TEXT NOT NULL,
  -- the section or the exercise that the reason names
  about   TEXT NOT NULL,
  score   {{real}} NOT NULL,
  weight  {{real}} NOT NULL,
  at      {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX progress_evidence_source ON progress_evidence (person, concept, source);
CREATE INDEX progress_evidence_from ON progress_evidence (person, source);

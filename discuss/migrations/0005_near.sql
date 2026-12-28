-- The concepts that a question is about. A reader of events fills the table, so it comes a moment after the question. A name is the one that the concept had at that time.
CREATE TABLE discuss_near (
  thread  {{int}} NOT NULL,
  concept TEXT NOT NULL,
  PRIMARY KEY (thread, concept)
) {{strict}};

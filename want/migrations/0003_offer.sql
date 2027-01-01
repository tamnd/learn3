-- The things that other people sent to a person for their list. A row stays after the answer, so nobody can send the same thing twice, and the sender never sees the answer.
CREATE TABLE want_offer (
  person {{int}} NOT NULL,
  sender {{int}} NOT NULL,
  object TEXT NOT NULL,
  at     {{int}} NOT NULL,
  -- 1 until the person answers
  open   {{int}} NOT NULL,
  PRIMARY KEY (person, sender, object)
) {{strict}};
CREATE INDEX want_offer_sender ON want_offer (sender, person);

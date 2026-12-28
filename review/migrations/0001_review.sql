-- A card and what the schedule knows of it. It is private, so it has no audience.
CREATE TABLE review_card (
  id         {{id}},
  person     {{int}} NOT NULL,
  -- the thing in a book, or the note with the card
  source     TEXT NOT NULL,
  -- the two sides of a card in a note, as Markdown. They are empty for a card of a book: its text comes from the book each time, so a new edition corrects it
  front      TEXT NOT NULL,
  back       TEXT NOT NULL,
  -- 0 new, 1 learning, 2 review, 3 learning again
  state      {{int}} NOT NULL,
  stability  {{real}} NOT NULL,
  difficulty {{real}} NOT NULL,
  days       {{int}} NOT NULL,
  reps       {{int}} NOT NULL,
  lapses     {{int}} NOT NULL,
  steps      {{int}} NOT NULL,
  last       {{int}} NOT NULL,
  due        {{int}} NOT NULL,
  -- when the card went away from its note. It can come back for some time
  off        {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX review_card_book ON review_card (person, source) WHERE front = '';
CREATE INDEX review_card_source ON review_card (person, source);
CREATE INDEX review_card_due ON review_card (person, due);

-- Every answer. It makes it possible to take the last one back, and to fit the schedule to a person later.
CREATE TABLE review_log (
  id     {{id}},
  person {{int}} NOT NULL,
  card   {{int}} NOT NULL,
  grade  {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  -- the time that the answer took, in milliseconds
  took   {{int}} NOT NULL,
  -- the schedule of the card before the answer, as JSON
  before TEXT NOT NULL
) {{strict}};
CREATE INDEX review_log_person ON review_log (person, id);
CREATE INDEX review_log_card ON review_log (card, id);

CREATE TABLE review_setting (
  person  {{int}} PRIMARY KEY,
  minutes {{int}} NOT NULL,
  -- the time zone of the person, as Asia/Ho_Chi_Minh, or empty
  zone    TEXT NOT NULL
) {{strict}};

-- The things that a person wants to learn, in their own order. It is private, so it has no audience.
CREATE TABLE want_item (
  id      {{id}},
  person  {{int}} NOT NULL,
  -- a smaller number is higher on the list. It can be below zero
  place   {{int}} NOT NULL,
  -- a reference, or empty for a thing in the words of the person
  object  TEXT NOT NULL,
  title   TEXT NOT NULL,
  address TEXT NOT NULL,
  at      {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX want_item_object ON want_item (person, object) WHERE object <> '';
CREATE INDEX want_item_place ON want_item (person, place);

-- The books that a person learned. A row with again = 1 is a book that they opened once more, and it keeps its date.
CREATE TABLE want_learned (
  person {{int}} NOT NULL,
  object TEXT NOT NULL,
  at     {{int}} NOT NULL,
  again  {{int}} NOT NULL,
  PRIMARY KEY (person, object)
) {{strict}};

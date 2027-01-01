-- The pages of a person on other sites. "proved" is the time when that page linked back for the first time, or 0. "look" is the time of the next look at it, and "misses" counts the looks without a link since the last one with a link.
CREATE TABLE account_place (
  person {{int}} NOT NULL,
  place  {{int}} NOT NULL,
  url    TEXT NOT NULL,
  proved {{int}} NOT NULL DEFAULT 0,
  look   {{int}} NOT NULL,
  misses {{int}} NOT NULL DEFAULT 0,
  PRIMARY KEY (person, place)
) {{strict}};
CREATE INDEX account_place_look ON account_place (look);

-- The name of the person on Mastodon, as @kim@example.social. The public texts of the person carry it.
ALTER TABLE account_user ADD COLUMN mastodon TEXT NOT NULL DEFAULT '';

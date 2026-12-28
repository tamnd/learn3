CREATE TABLE group_channel (
  id      {{id}},
  grp     {{int}} NOT NULL,
  name    TEXT NOT NULL,
  about   TEXT NOT NULL,
  -- the feature that fills it, as chat
  kind    TEXT NOT NULL,
  -- channels with the same heading stand together
  heading TEXT NOT NULL,
  place   {{int}} NOT NULL,
  -- some members cannot see it, so its texts are in its own space and not in the one of the group
  own     {{int}} NOT NULL
) {{strict}};
CREATE INDEX group_channel_order ON group_channel (grp, own, place);

-- What is different in one channel. A rule is for one person, for one role, or for everybody when both are 0.
CREATE TABLE group_rule (
  channel {{int}} NOT NULL,
  grp     {{int}} NOT NULL,
  role    {{int}} NOT NULL,
  person  {{int}} NOT NULL,
  allow   {{int}} NOT NULL,
  deny    {{int}} NOT NULL,
  PRIMARY KEY (channel, role, person)
) {{strict}};
CREATE INDEX group_rule_group ON group_rule (grp);
CREATE INDEX group_rule_person ON group_rule (person);

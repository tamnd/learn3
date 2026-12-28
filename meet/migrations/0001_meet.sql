CREATE TABLE meet_meeting (
  id      {{id}},
  -- the channel of a group
  channel {{int}} NOT NULL,
  -- who can read it, the same as for the channel
  aud     {{int}} NOT NULL,
  aud_id  {{int}} NOT NULL,
  -- the first meeting of the ones that a person made together, or 0
  series  {{int}} NOT NULL,
  title   TEXT NOT NULL,
  starts  {{int}} NOT NULL,
  ends    {{int}} NOT NULL,
  -- the time zone in which the group thinks about the hour, as "Asia/Ho_Chi_Minh"
  zone    TEXT NOT NULL,
  -- a place or a link
  place   TEXT NOT NULL,
  note    TEXT NOT NULL,
  version {{int}} NOT NULL,
  changed {{int}} NOT NULL
) {{strict}};
CREATE INDEX meet_meeting_channel ON meet_meeting (channel, starts);
CREATE INDEX meet_meeting_space ON meet_meeting (aud_id, ends);

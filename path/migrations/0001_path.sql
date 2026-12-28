-- A path: steps that lead a person to a goal.
CREATE TABLE path_path (
  id      {{id}},
  author  {{int}} NOT NULL,
  aud     {{int}} NOT NULL,
  aud_id  {{int}} NOT NULL,
  title   TEXT NOT NULL,
  why     TEXT NOT NULL,
  -- the references of the goals, as JSON
  goals   TEXT NOT NULL,
  -- the steps in their order, as JSON. They are read and changed together
  steps   TEXT NOT NULL,
  size    {{int}} NOT NULL,
  -- the number for the next new step. A step keeps its number, so a tick stays with it
  next    {{int}} NOT NULL,
  -- the path that this one is a copy of, or 0
  source  {{int}} NOT NULL,
  version {{int}} NOT NULL,
  changed {{int}} NOT NULL,
  -- when the author put the path away, or 0
  away    {{int}} NOT NULL,
  -- a moderator hid it
  hidden  {{int}} NOT NULL
) {{strict}};
CREATE INDEX path_path_author ON path_path (author, id);
CREATE INDEX path_path_public ON path_path (aud, id);

-- The steps that a person ticked. It is private to the person.
CREATE TABLE path_tick (
  person {{int}} NOT NULL,
  path   {{int}} NOT NULL,
  step   {{int}} NOT NULL,
  at     {{int}} NOT NULL,
  PRIMARY KEY (person, path, step)
) {{strict}};
CREATE INDEX path_tick_path ON path_tick (path);

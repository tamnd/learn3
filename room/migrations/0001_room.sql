-- The study rooms of groups. A row has the clock of the room and no person. Who is there now is only in the memory of the processes.
CREATE TABLE room_room (
  id      {{id}},
  grp     {{int}} NOT NULL,
  began   {{int}} NOT NULL,
  -- 0 while the room is open. A room that nobody called for a few minutes is over too, and the next one writes its end
  ended   {{int}} NOT NULL,
  -- the last time that a person was there, at most one minute old
  seen    {{int}} NOT NULL,
  -- the minutes of work and of the break
  work    {{int}} NOT NULL,
  rest    {{int}} NOT NULL,
  -- the largest number of people at the same time
  people  {{int}} NOT NULL,
  -- the address of a call, or empty
  address TEXT NOT NULL
) {{strict}};
CREATE INDEX room_room_grp ON room_room (grp, began);
CREATE UNIQUE INDEX room_room_open ON room_room (grp) WHERE ended = 0;

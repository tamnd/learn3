-- What a group reads together: one chapter, with a day when they want to be at its end.
CREATE TABLE group_goal (
  grp    {{int}} PRIMARY KEY,
  -- the first page of the chapter, as section:math/L1/01-lines
  thing  TEXT NOT NULL,
  -- the day, as a number of days after 1 January 1970, or 0
  until  {{int}} NOT NULL
) {{strict}};

-- 1 when the person shows the group where they are in the chapter and on which days they worked.
ALTER TABLE group_member ADD COLUMN shown {{int}} NOT NULL DEFAULT 0;

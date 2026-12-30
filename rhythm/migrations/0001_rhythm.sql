-- The days on which a person worked, as days after 1 January 1970. It is private, so it has no audience.
CREATE TABLE rhythm_day (
  person {{int}} NOT NULL,
  day    {{int}} NOT NULL,
  PRIMARY KEY (person, day)
) {{strict}};

-- How many days in a week a person wants to work, from a week on. The week is its Monday. The row with the week 0 also says that the days before are counted.
CREATE TABLE rhythm_goal (
  person {{int}} NOT NULL,
  week   {{int}} NOT NULL,
  days   {{int}} NOT NULL,
  PRIMARY KEY (person, week)
) {{strict}};

-- The weeks in which a person has a pause.
CREATE TABLE rhythm_pause (
  person {{int}} NOT NULL,
  week   {{int}} NOT NULL,
  PRIMARY KEY (person, week)
) {{strict}};

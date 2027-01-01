-- The reminder to learn, as the minute of the day in the time of the person, or -1 for none. "missed" counts the reminders after the last visit.
ALTER TABLE notify_person ADD COLUMN remind {{int}} NOT NULL DEFAULT -1;
ALTER TABLE notify_person ADD COLUMN reminded {{int}} NOT NULL DEFAULT 0;
ALTER TABLE notify_person ADD COLUMN missed {{int}} NOT NULL DEFAULT 0;
CREATE INDEX notify_person_remind ON notify_person (person) WHERE remind >= 0;

-- 1 for a person who wants the letter of the week, and when the last one went out.
ALTER TABLE notify_person ADD COLUMN week {{int}} NOT NULL DEFAULT 0;
ALTER TABLE notify_person ADD COLUMN week_sent {{int}} NOT NULL DEFAULT 0;
CREATE INDEX notify_person_week ON notify_person (person) WHERE week = 1;

-- The time zone of the person, as Asia/Ho_Chi_Minh. It says when a day begins. It is empty until the browser or the person gives it.
ALTER TABLE account_user ADD COLUMN zone TEXT NOT NULL DEFAULT '';

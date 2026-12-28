-- The channel of a group that a thread is in. It is zero for a thread that everybody can read.
ALTER TABLE discuss_thread ADD COLUMN channel {{int}} NOT NULL DEFAULT 0;
CREATE INDEX discuss_thread_channel ON discuss_thread (channel, active) WHERE channel <> 0;

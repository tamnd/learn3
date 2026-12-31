-- The feed has the questions in the order in which people asked them.
CREATE INDEX discuss_thread_newest ON discuss_thread (id) WHERE kind = 'question' AND channel = 0;

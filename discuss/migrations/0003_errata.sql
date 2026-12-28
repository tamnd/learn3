-- A report of an error in a book is a thread too. Many reports can be about one thing, so the index has only the rooms now.
DROP INDEX discuss_thread_room;
CREATE UNIQUE INDEX discuss_thread_room ON discuss_thread (about, place) WHERE kind IN ('comments', 'talk');

-- What a report has more than a question. The sum is the one of the text that the reporter saw. Checked is the last edition that the program compared, and changed is the edition with another text, until somebody says that it is right.
CREATE TABLE discuss_erratum (
  thread  {{id}},
  edition TEXT NOT NULL,
  lang    TEXT NOT NULL,
  quote   TEXT NOT NULL,
  state   TEXT NOT NULL,
  issue   TEXT NOT NULL,
  sum     TEXT NOT NULL,
  checked TEXT NOT NULL,
  changed TEXT NOT NULL
) {{strict}};
CREATE INDEX discuss_erratum_state ON discuss_erratum (state, thread);

-- A proof that a learner gives to other people for a check is a thread too. The version is the one of the thread when the proof itself changed for the last time. The verdict is empty until the checks agree.
CREATE TABLE discuss_proof (
  thread  {{id}},
  attempt {{int}} NOT NULL,
  version {{int}} NOT NULL,
  hint    {{int}} NOT NULL,
  state   TEXT NOT NULL,
  verdict TEXT NOT NULL
) {{strict}};
CREATE UNIQUE INDEX discuss_proof_attempt ON discuss_proof (attempt);
CREATE INDEX discuss_proof_state ON discuss_proof (state, thread);

-- What a check has more than a comment. The version is the one of the proof that the person read. Confirmed is the last version for which the check was confirmed, or 0.
CREATE TABLE discuss_check (
  comment   {{id}},
  thread    {{int}} NOT NULL,
  person    {{int}} NOT NULL,
  verdict   TEXT NOT NULL,
  version   {{int}} NOT NULL,
  confirmed {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX discuss_check_person ON discuss_check (thread, person);

CREATE TABLE discuss_remark (
  comment {{int}} NOT NULL,
  step    {{int}} NOT NULL,
  body    TEXT NOT NULL,
  html    TEXT NOT NULL,
  PRIMARY KEY (comment, step)
) {{strict}};

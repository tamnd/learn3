CREATE TABLE moderate_case (
  id      {{id}},
  object  TEXT NOT NULL,
  author  {{int}} NOT NULL,
  title   TEXT NOT NULL,
  body    TEXT NOT NULL,
  reports {{int}} NOT NULL,
  closed  {{int}} NOT NULL
) {{strict}};
CREATE UNIQUE INDEX moderate_case_open ON moderate_case (object) WHERE closed = 0;
CREATE INDEX moderate_case_object ON moderate_case (object, id);
CREATE INDEX moderate_case_author ON moderate_case (author, id);
CREATE INDEX moderate_case_closed ON moderate_case (closed);

CREATE TABLE moderate_report (
  id      {{id}},
  case_id {{int}} NOT NULL,
  person  {{int}} NOT NULL,
  reason  TEXT NOT NULL,
  note    TEXT NOT NULL
) {{strict}};
CREATE UNIQUE INDEX moderate_report_case ON moderate_report (case_id, person);
CREATE INDEX moderate_report_person ON moderate_report (person, id);

CREATE TABLE moderate_action (
  id        {{id}},
  case_id   {{int}} NOT NULL,
  moderator {{int}} NOT NULL,
  person    {{int}} NOT NULL,
  kind      TEXT NOT NULL,
  reason    TEXT NOT NULL,
  until     {{int}} NOT NULL,
  answers   {{int}} NOT NULL
) {{strict}};
CREATE INDEX moderate_action_case ON moderate_action (case_id, id);
CREATE INDEX moderate_action_person ON moderate_action (person, id);

CREATE TABLE moderate_appeal (
  action  {{int}} PRIMARY KEY,
  case_id {{int}} NOT NULL,
  person  {{int}} NOT NULL,
  body    TEXT NOT NULL,
  at      {{int}} NOT NULL,
  answer  {{int}} NOT NULL
) {{strict}};
CREATE INDEX moderate_appeal_open ON moderate_appeal (at) WHERE answer = 0;
CREATE INDEX moderate_appeal_case ON moderate_appeal (case_id);
CREATE INDEX moderate_appeal_person ON moderate_appeal (person);

CREATE TABLE moderate_person (
  person {{int}} PRIMARY KEY,
  until  {{int}} NOT NULL,
  reason TEXT NOT NULL,
  unseen {{int}} NOT NULL
) {{strict}};

CREATE TABLE moderate_total (
  quarter TEXT NOT NULL,
  what    TEXT NOT NULL,
  n       {{int}} NOT NULL,
  PRIMARY KEY (quarter, what)
) {{strict}};

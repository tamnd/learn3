CREATE TABLE post_poll (
  post   {{id}},
  ends   {{int}} NOT NULL,
  voters {{int}} NOT NULL
) {{strict}};

CREATE TABLE post_choice (
  post   {{int}} NOT NULL,
  n      {{int}} NOT NULL,
  body   TEXT NOT NULL,
  html   TEXT NOT NULL,
  html_v {{int}} NOT NULL,
  votes  {{int}} NOT NULL,
  PRIMARY KEY (post, n)
) {{strict}};

CREATE TABLE post_vote (
  post   {{int}} NOT NULL,
  person {{int}} NOT NULL,
  n      {{int}} NOT NULL,
  PRIMARY KEY (post, person)
) {{strict}};
CREATE INDEX post_vote_person ON post_vote (person, post);

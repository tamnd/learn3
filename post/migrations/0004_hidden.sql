-- The posts that a moderator hid, with the audience that they had. The post itself is private, so all filters work.
CREATE TABLE post_hidden (
  post   {{int}} PRIMARY KEY,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL
) {{strict}};

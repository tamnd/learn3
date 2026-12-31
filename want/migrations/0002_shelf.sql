-- Who can see the learned books of a person and how far they are in the other ones. Without a row, only the person sees it.
CREATE TABLE want_shelf (
  person {{int}} PRIMARY KEY,
  aud    {{int}} NOT NULL,
  aud_id {{int}} NOT NULL
) {{strict}};

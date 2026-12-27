CREATE TABLE account_mail (
  person  {{id}},
  address TEXT NOT NULL UNIQUE,
  made    {{int}} NOT NULL
) {{strict}};

-- A link that a letter has. The person is 0 when nobody has the address, and mailbox is a hash of the address. The address itself is there only when the link confirms it.
CREATE TABLE account_link (
  hash    TEXT PRIMARY KEY,
  person  {{int}} NOT NULL,
  mailbox TEXT NOT NULL,
  address TEXT NOT NULL,
  ends    {{int}} NOT NULL
) {{strict}};
CREATE INDEX account_link_mailbox ON account_link (mailbox, ends);
CREATE INDEX account_link_person ON account_link (person, ends);
CREATE INDEX account_link_ends ON account_link (ends);

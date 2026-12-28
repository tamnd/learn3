CREATE TABLE group_group (
  id       {{id}},
  owner    {{int}} NOT NULL,
  name     TEXT NOT NULL,
  about    TEXT NOT NULL,
  rules    TEXT NOT NULL,
  -- open, listed or hidden
  door     TEXT NOT NULL,
  template TEXT NOT NULL,
  -- what each member may do, as bits
  rights   {{int}} NOT NULL,
  members  {{int}} NOT NULL,
  -- a moderator of the site hid it from everybody who is not in it
  shut     {{int}} NOT NULL
) {{strict}};
CREATE INDEX group_group_owner ON group_group (owner, id);
CREATE INDEX group_group_door ON group_group (door, id);

-- The number says when the person came, and gives the order.
CREATE TABLE group_member (
  id     {{id}},
  grp    {{int}} NOT NULL,
  person {{int}} NOT NULL,
  -- a second owner
  co     {{int}} NOT NULL,
  UNIQUE (grp, person)
) {{strict}};
CREATE INDEX group_member_person ON group_member (person, grp);
CREATE INDEX group_member_order ON group_member (grp, id);

CREATE TABLE group_role (
  id     {{id}},
  grp    {{int}} NOT NULL,
  name   TEXT NOT NULL,
  -- a person can change the people and the roles with a lower place
  place  {{int}} NOT NULL,
  rights {{int}} NOT NULL
) {{strict}};
CREATE INDEX group_role_group ON group_role (grp, place);

CREATE TABLE group_member_role (
  grp    {{int}} NOT NULL,
  person {{int}} NOT NULL,
  role   {{int}} NOT NULL,
  PRIMARY KEY (grp, person, role)
) {{strict}};
CREATE INDEX group_member_role_role ON group_member_role (role, person);

-- The people who wait for an answer.
CREATE TABLE group_ask (
  id     {{id}},
  grp    {{int}} NOT NULL,
  person {{int}} NOT NULL,
  words  TEXT NOT NULL,
  UNIQUE (grp, person)
) {{strict}};
CREATE INDEX group_ask_order ON group_ask (grp, id);
CREATE INDEX group_ask_person ON group_ask (person);

-- The people who were removed and cannot come back alone.
CREATE TABLE group_out (
  id     {{id}},
  grp    {{int}} NOT NULL,
  person {{int}} NOT NULL,
  UNIQUE (grp, person)
) {{strict}};
CREATE INDEX group_out_order ON group_out (grp, id);
CREATE INDEX group_out_person ON group_out (person);

CREATE TABLE group_invite (
  code   TEXT PRIMARY KEY,
  grp    {{int}} NOT NULL,
  author {{int}} NOT NULL,
  -- the role that the new member gets, or 0
  role   {{int}} NOT NULL,
  uses   {{int}} NOT NULL,
  made   {{int}} NOT NULL,
  ends   {{int}} NOT NULL
) {{strict}};
CREATE INDEX group_invite_group ON group_invite (grp, made);
CREATE INDEX group_invite_author ON group_invite (author);
CREATE INDEX group_invite_ends ON group_invite (ends);

-- What the people who run a group did.
CREATE TABLE group_audit (
  id     {{id}},
  grp    {{int}} NOT NULL,
  actor  {{int}} NOT NULL,
  what   TEXT NOT NULL,
  -- the person whom it is about, or 0
  person {{int}} NOT NULL,
  -- the name of a role
  name   TEXT NOT NULL
) {{strict}};
CREATE INDEX group_audit_order ON group_audit (grp, id);

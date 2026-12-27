CREATE TABLE blob_picture (
  id         {{id}},
  owner      {{int}} NOT NULL,
  small      TEXT NOT NULL,
  small_kind TEXT NOT NULL,
  large      TEXT NOT NULL,
  large_kind TEXT NOT NULL,
  width      {{int}} NOT NULL,
  height     {{int}} NOT NULL,
  used       {{int}} NOT NULL
) {{strict}};
CREATE INDEX blob_picture_owner ON blob_picture (owner, used);
CREATE INDEX blob_picture_small ON blob_picture (small);
CREATE INDEX blob_picture_large ON blob_picture (large) WHERE large <> '';

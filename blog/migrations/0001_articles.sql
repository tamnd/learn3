-- The text that the author works on. Readers never see it: they see the last row of blog_revision.
CREATE TABLE blog_article (
  id        {{id}},
  author    {{int}} NOT NULL,
  aud       {{int}} NOT NULL,
  aud_id    {{int}} NOT NULL,
  title     TEXT NOT NULL,
  summary   TEXT NOT NULL,
  body      TEXT NOT NULL,
  lang      TEXT NOT NULL,
  licence   TEXT NOT NULL,
  canonical TEXT NOT NULL,
  about     TEXT NOT NULL,
  -- The name in the address that the author wants, and the one that the article has. The second one is empty before the first publishing.
  slug      TEXT NOT NULL,
  name      TEXT NOT NULL,
  start     TEXT NOT NULL,
  version   {{int}} NOT NULL,
  -- A new id at each save, and one at the first publishing. An id has the time, and no two articles have the same one, so a list can go on from it.
  saved     {{int}} NOT NULL,
  published {{int}} NOT NULL,
  due       {{int}} NOT NULL,
  live      {{int}} NOT NULL,
  hidden    {{int}} NOT NULL,
  changed   {{int}} NOT NULL,
  revision  {{int}} NOT NULL
) {{strict}};
CREATE INDEX blog_article_saved ON blog_article (author, saved);
CREATE INDEX blog_article_author ON blog_article (author, published) WHERE live = 1;
CREATE INDEX blog_article_published ON blog_article (published) WHERE live = 1 AND aud = 2;
CREATE INDEX blog_article_due ON blog_article (due) WHERE due > 0;

CREATE TABLE blog_revision (
  article   {{int}} NOT NULL,
  n         {{int}} NOT NULL,
  title     TEXT NOT NULL,
  summary   TEXT NOT NULL,
  body      TEXT NOT NULL,
  lang      TEXT NOT NULL,
  licence   TEXT NOT NULL,
  canonical TEXT NOT NULL,
  about     TEXT NOT NULL,
  heading   TEXT NOT NULL,
  html      TEXT NOT NULL,
  html_v    {{int}} NOT NULL,
  start     TEXT NOT NULL,
  at        {{int}} NOT NULL,
  PRIMARY KEY (article, n)
) {{strict}};

-- All names that the articles of a person had, so an old address still works.
CREATE TABLE blog_name (
  author  {{int}} NOT NULL,
  name    TEXT NOT NULL,
  article {{int}} NOT NULL,
  PRIMARY KEY (author, name)
) {{strict}};
CREATE INDEX blog_name_article ON blog_name (article);

-- The tags in the public text, and the concepts that the author says the article explains.
CREATE TABLE blog_about (
  kind    TEXT NOT NULL,
  name    TEXT NOT NULL,
  article {{int}} NOT NULL,
  PRIMARY KEY (kind, name, article)
) {{strict}};
CREATE INDEX blog_about_article ON blog_about (article);

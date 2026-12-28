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
  revision  {{int}} NOT NULL,
  -- The article that this one is a translation of, or zero.
  origin    {{int}} NOT NULL,
  -- The series, or zero, and the place in it. Readers see a change of these at once.
  series    {{int}} NOT NULL,
  part      {{int}} NOT NULL
) {{strict}};
CREATE INDEX blog_article_saved ON blog_article (author, saved);
CREATE INDEX blog_article_author ON blog_article (author, published) WHERE live = 1;
CREATE INDEX blog_article_published ON blog_article (published) WHERE live = 1 AND aud = 2;
CREATE INDEX blog_article_due ON blog_article (due) WHERE due > 0;
CREATE INDEX blog_article_series ON blog_article (series, part) WHERE series > 0;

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
  -- What was wrong in the text before, in the words of the author.
  correction TEXT NOT NULL,
  at        {{int}} NOT NULL,
  PRIMARY KEY (article, n)
) {{strict}};

-- A series without articles does not stay.
CREATE TABLE blog_series (
  id      {{id}},
  author  {{int}} NOT NULL,
  name    TEXT NOT NULL,
  title   TEXT NOT NULL,
  summary TEXT NOT NULL
) {{strict}};
CREATE UNIQUE INDEX blog_series_title ON blog_series (author, title);

-- All names that the articles and the series of a person had, so an old address still works. The column article has the id of either.
CREATE TABLE blog_name (
  author  {{int}} NOT NULL,
  name    TEXT NOT NULL,
  article {{int}} NOT NULL,
  PRIMARY KEY (author, name)
) {{strict}};
CREATE INDEX blog_name_article ON blog_name (article);

-- The tags in the public text, the concepts that the author says the article explains, and the article that it is a translation of.
CREATE TABLE blog_about (
  kind    TEXT NOT NULL,
  name    TEXT NOT NULL,
  article {{int}} NOT NULL,
  PRIMARY KEY (kind, name, article)
) {{strict}};
CREATE INDEX blog_about_article ON blog_about (article);

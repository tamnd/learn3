package blog

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// one returns an article of the viewer.
func (s *Service) one(ctx context.Context, v access.Viewer, article id.ID) (a row, err error) {
	if !v.SignedIn() {
		return a, errGone
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		a, err = tx.One[row]("SELECT "+columns+" FROM blog_article t WHERE t.id = ? AND t.author = ?", article, v.User)
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return a, err
}

// handle returns the name of a person for an address. It is empty when the account is closed.
func (s *Service) handle(ctx context.Context, person id.ID) (string, error) {
	people, err := s.opt.People.People(ctx, []id.ID{person})
	return people[person].Handle, err
}

func (s *Service) draft(ctx context.Context, a row) (Draft, error) {
	handle, err := s.handle(ctx, a.Author)
	return s.show(a, handle), err
}

// Get returns an article as its author works on it. Only the author can see it.
func (s *Service) Get(ctx context.Context, v access.Viewer, article id.ID) (Draft, error) {
	a, err := s.one(ctx, v, article)
	if err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// PageSize is the number of articles in a part of a list.
const PageSize = 50

// brief is columns without the text.
const brief = "t.id, t.author, t.aud, t.aud_id, t.title, t.summary, '' AS body, t.lang, t.licence, t.canonical, t.about" + others

// Mine returns the articles of the viewer, also the private ones. Before is zero for the first part, and then it is Next of the part before.
func (s *Service) Mine(ctx context.Context, v access.Viewer, before id.ID) (Drafts, error) {
	l := Drafts{Drafts: []Draft{}}
	if !v.SignedIn() {
		return l, errs.New(errs.SignIn, "sign in to see your articles")
	}
	handle, err := s.handle(ctx, v.User)
	if err != nil {
		return l, err
	}
	where, args := "", []any{v.User}
	if before > 0 {
		where = " AND t.saved < ?"
		args = append(args, before)
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err = tx.All[row]("SELECT "+brief+" FROM blog_article t WHERE t.author = ?"+where+" ORDER BY t.saved DESC LIMIT ?", append(args, PageSize+1)...)
		return err
	})
	if err != nil {
		return l, err
	}
	if len(rows) > PageSize {
		rows = rows[:PageSize]
		l.Next = rows[PageSize-1].Saved
	}
	for _, a := range rows {
		l.Drafts = append(l.Drafts, s.show(a, handle))
	}
	return l, nil
}

// Create makes a draft. All its fields can be empty until somebody publishes it.
func (s *Service) Create(ctx context.Context, v access.Viewer, c Change) (Draft, error) {
	if !v.SignedIn() {
		return Draft{}, errs.New(errs.SignIn, "sign in to write an article")
	}
	a := row{ID: s.opt.IDs.Next(), Author: v.User, Version: 1}
	a.Saved, a.Lang = a.ID, v.Lang
	if !aLang.MatchString(a.Lang) {
		a.Lang = "en"
	}
	if err := s.apply(ctx, &a, c); err != nil {
		return Draft{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Draft{}, err
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.join(tx, &a); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO blog_article (id, author, aud, aud_id, title, summary, body, lang, licence, canonical, about, slug, name, start, version, saved, published, due, live, hidden, changed, revision, origin, series, part) VALUES (?, ?, 0, 0, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 1, ?, 0, 0, 0, 0, 0, 0, ?, ?, ?)",
			a.ID, a.Author, a.Title, a.Summary, a.Body, a.Lang, a.Licence, a.Canonical, a.About, a.Slug, a.Start, a.Saved, a.Origin, a.Series, a.Part)
		return err
	})
	if err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// Save changes the text that the author works on. When the article has another version than the writer started from, the error has the kind Conflict and nothing is stored.
func (s *Service) Save(ctx context.Context, v access.Viewer, article id.ID, c Change) (Draft, error) {
	a, err := s.one(ctx, v, article)
	if err != nil {
		return Draft{}, err
	}
	was := a
	if err := s.apply(ctx, &a, c); err != nil {
		return Draft{}, err
	}
	if a == was {
		return s.draft(ctx, a) // a save that is sent again is no conflict
	}
	if c.Version != a.Version {
		return Draft{}, errBoth
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Draft{}, err
	}
	a.Version++
	a.Saved = s.opt.IDs.Next()
	a.Changed = a.Changed || a.fields != was.fields || a.Slug != was.Slug || a.Origin != was.Origin
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if a.SeriesTitle != was.SeriesTitle {
			if err := s.join(tx, &a); err != nil {
				return err
			}
		}
		k, err := tx.Exec("UPDATE blog_article SET title = ?, summary = ?, body = ?, lang = ?, licence = ?, canonical = ?, about = ?, slug = ?, start = ?, version = ?, saved = ?, changed = ?, origin = ?, series = ?, part = ? WHERE id = ? AND version = ?",
			a.Title, a.Summary, a.Body, a.Lang, a.Licence, a.Canonical, a.About, a.Slug, a.Start, a.Version, a.Saved, a.Changed, a.Origin, a.Series, a.Part, a.ID, was.Version)
		if err != nil {
			return err
		}
		if k == 0 {
			return errBoth
		}
		return sweep(tx, a.Author)
	})
	if err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// ready checks that an article can go out now or later.
func (s *Service) ready(ctx context.Context, a row, v access.Viewer) error {
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return err
		}
	}
	if doc.Slug(a.Title) == "" {
		return errs.Field("title", "an article has a title with a letter or a number in it")
	}
	if a.Start == "" {
		return errs.Field("text", "the article has no text yet")
	}
	return nil
}

// Publish shows the text to everybody. For an article that is public already, readers get the changes. The version is the one that the author looked at. A correction says what was wrong in the text before. The article shows it, and it stays there. It can be empty.
func (s *Service) Publish(ctx context.Context, v access.Viewer, article id.ID, version int, correction string) (Draft, error) {
	correction = oneLine(correction)
	a, err := s.one(ctx, v, article)
	if err != nil {
		return Draft{}, err
	}
	if version != a.Version {
		return Draft{}, errBoth
	}
	if correction != "" && a.Published == 0 {
		return Draft{}, errs.Field("correction", "nobody read this article before, so it has nothing to correct")
	}
	if err := limit("correction", correction, MaxSummary); err != nil {
		return Draft{}, err
	}
	if a.Live && !a.Changed && correction == "" {
		return s.draft(ctx, a)
	}
	if err := s.ready(ctx, a, v); err != nil {
		return Draft{}, err
	}
	if err := s.opt.Pace.Person(v.User, 5); err != nil {
		return Draft{}, err
	}
	if err := s.publish(ctx, &a, correction, v.Staff, true); err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// publish copies the working text to the public one. With own, the address is what the author asks for or an error, and without it, another free one is good too.
func (s *Service) publish(ctx context.Context, a *row, correction string, staff, own bool) error {
	d, before := s.parse(a.Body), a.Live
	html, _ := s.html.Render(d)
	about := s.mentions(a.fields)
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if a.Published == 0 && !staff {
			if err := s.newcomer(tx, a.Author); err != nil {
				return err
			}
		}
		base, asked := a.Slug, a.Slug != "" && own
		if base == "" {
			base = a.Name // the author took the field away, so the address stays
		}
		if base == "" {
			base = doc.Slug(a.Title)
		}
		var err error
		if a.Name, err = claim(tx, a.Author, a.ID, base, asked); err != nil {
			return err
		}
		a.Slug, a.Live, a.Changed, a.Due = a.Name, true, false, time.Time{}
		if !a.Hidden {
			a.Audience = access.Everybody
		}
		kind := "article.edited"
		if a.Published == 0 {
			a.Published, kind = s.opt.IDs.Next(), "article.created"
		}
		last, err := tx.All[fields]("SELECT title, summary, body, lang, licence, canonical, about FROM blog_revision WHERE article = ? AND n = ?", a.ID, a.Revision)
		if err != nil {
			return err
		}
		if len(last) == 0 || last[0] != a.fields || correction != "" {
			a.Revision++
			if _, err := tx.Exec("INSERT INTO blog_revision (article, n, title, summary, body, lang, licence, canonical, about, heading, html, html_v, start, correction, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				a.ID, a.Revision, a.Title, a.Summary, a.Body, a.Lang, a.Licence, a.Canonical, a.About, s.heading(a.Title), html, doc.Version, a.Start, correction, s.now()); err != nil {
				return err
			}
		}
		k, err := tx.Exec("UPDATE blog_article SET aud = ?, aud_id = ?, slug = ?, name = ?, published = ?, due = 0, live = 1, changed = 0, revision = ? WHERE id = ? AND version = ? AND live = ?",
			a.Level, a.Space, a.Slug, a.Name, a.Published, a.Revision, a.ID, a.Version, before)
		if err != nil {
			return err
		}
		if k == 0 {
			return errBoth
		}
		if _, err := tx.Exec("DELETE FROM blog_about WHERE article = ?", a.ID); err != nil {
			return err
		}
		for _, r := range about {
			if r.Kind != ref.Tag && r.Kind != ref.Concept {
				continue
			}
			if r.Kind == ref.Concept && !slices.Contains(a.about(), r) {
				continue // a link to a concept does not explain it
			}
			if _, err := tx.Exec("INSERT INTO blog_about (kind, name, article) VALUES (?, ?, ?) ON CONFLICT (kind, name, article) DO NOTHING", string(r.Kind), r.Key, a.ID); err != nil {
				return err
			}
		}
		if a.Origin != 0 {
			if _, err := tx.Exec("INSERT INTO blog_about (kind, name, article) VALUES (?, ?, ?)", original, a.Origin.String(), a.ID); err != nil {
				return err
			}
		}
		return s.event(tx, kind, *a, about)
	})
}

// mentions returns the concepts that a text explains, and then the references and the tags in it.
func (s *Service) mentions(f fields) []ref.Ref {
	d, list := s.parse(f.Body), f.about()
	for _, r := range d.Refs() {
		if !slices.Contains(list, r) {
			list = append(list, r)
		}
	}
	for _, t := range d.Tags() {
		list = append(list, ref.Ref{Kind: ref.Tag, Key: t})
	}
	return list
}

// newcomer returns an error for a new person who published enough for one day. The id of a person has the time of the sign-up.
func (s *Service) newcomer(tx *db.Tx, person id.ID) error {
	const day = 24 * time.Hour
	n := s.opt.Newcomers
	if s.now().Sub(person.Time()) >= time.Duration(n.Days)*day {
		return nil
	}
	out, err := tx.One[int]("SELECT COUNT(*) FROM blog_article WHERE author = ? AND published >= ?", person, max(id.At(s.now().Add(-day)), 1))
	if err == nil && out >= n.Articles {
		err = errs.New(errs.TooMany, "you are new here, so you can publish %d articles in one day. This limit goes away after some days", n.Articles)
	}
	return err
}

// claim gives an article or a series the name for its address. Without asked, it can get a number at its end. A name that another one had stays with that one, because old links lead there.
func claim(tx *db.Tx, author, thing id.ID, base string, asked bool) (string, error) {
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		if _, err := tx.Exec("INSERT INTO blog_name (author, name, article) VALUES (?, ?, ?) ON CONFLICT (author, name) DO NOTHING", author, name, thing); err != nil {
			return "", err
		}
		has, err := tx.One[id.ID]("SELECT article FROM blog_name WHERE author = ? AND name = ?", author, name)
		if err != nil {
			return "", err
		}
		if has == thing {
			return name, nil
		}
		if asked {
			return "", errTaken
		}
	}
}

// maxWait is the longest time until a scheduled article goes out.
const maxWait = 366 * 24 * time.Hour

// Schedule publishes a draft at a time. What the author writes until then goes out too.
func (s *Service) Schedule(ctx context.Context, v access.Viewer, article id.ID, version int, at time.Time) (Draft, error) {
	at = at.UTC().Truncate(time.Millisecond)
	a, err := s.one(ctx, v, article)
	switch {
	case err != nil:
		return Draft{}, err
	case version != a.Version:
		return Draft{}, errBoth
	case a.Live:
		return Draft{}, errs.New(errs.Conflict, "this article is public already")
	case !at.After(s.now()):
		return Draft{}, errs.Field("at", "this time is over")
	case at.Sub(s.now()) > maxWait:
		return Draft{}, errs.Field("at", "this time is more than one year away")
	}
	if err := s.ready(ctx, a, v); err != nil {
		return Draft{}, err
	}
	if err := s.opt.Pace.Person(v.User, 5); err != nil {
		return Draft{}, err
	}
	a.Due = at
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if a.Slug != "" {
			// The author is not there when the article goes out, so a name that is not free has to come out now.
			other, err := tx.One[int]("SELECT COUNT(*) FROM blog_name WHERE author = ? AND name = ? AND article <> ?", a.Author, a.Slug, a.ID)
			if err != nil {
				return err
			}
			if other > 0 {
				return errTaken
			}
		}
		k, err := tx.Exec("UPDATE blog_article SET due = ? WHERE id = ? AND version = ? AND live = 0", at, a.ID, a.Version)
		if err == nil && k == 0 {
			err = errBoth
		}
		return err
	})
	if err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// Due publishes the scheduled articles whose time came. One that cannot go out, as when a moderator stopped its author, is a draft again. One over the limit of a new person waits an hour.
func (s *Service) Due(ctx context.Context) error {
	var list []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row]("SELECT "+columns+" FROM blog_article t WHERE t.due > 0 AND t.due <= ? ORDER BY t.due LIMIT 100", s.now())
		return err
	})
	if err != nil {
		return err
	}
	var bad []error
	for _, a := range list {
		if err := s.due(ctx, a); err != nil {
			bad = append(bad, err) // the others do not wait for this one
		}
	}
	return errors.Join(bad...)
}

func (s *Service) due(ctx context.Context, a row) error {
	handle, err := s.handle(ctx, a.Author)
	if err != nil {
		return err
	}
	if err = errGone; handle != "" {
		if err = s.ready(ctx, a, access.Viewer{User: a.Author}); err == nil {
			err = s.publish(ctx, &a, "", false, false)
		}
	}
	if err == nil {
		return nil
	}
	var next time.Time
	switch errs.KindOf(err) {
	case errs.Internal:
		return err // the time is still there, so the next run tries again
	case errs.Conflict:
		return nil // the author saved a text at the same moment, and the next run has it
	case errs.TooMany:
		next = s.now().Add(time.Hour)
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE blog_article SET due = ? WHERE id = ? AND due = ?", next, a.ID, a.Due)
		return err
	})
}

// Unpublish makes an article a draft again. It takes a public article away from its readers, and it stops one that waits for its time. The address stays with the article.
func (s *Service) Unpublish(ctx context.Context, v access.Viewer, article id.ID) (Draft, error) {
	a, err := s.one(ctx, v, article)
	if err != nil {
		return Draft{}, err
	}
	live := a.Live
	a.Live, a.Due, a.Audience = false, time.Time{}, access.Audience{}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("UPDATE blog_article SET live = 0, due = 0, aud = 0, aud_id = 0 WHERE id = ?", a.ID); err != nil || !live {
			return err
		}
		return s.event(tx, "article.deleted", a, nil)
	})
	if err != nil {
		return Draft{}, err
	}
	return s.draft(ctx, a)
}

// Delete deletes an article with everything about it. Its address is free again.
func (s *Service) Delete(ctx context.Context, v access.Viewer, article id.ID) error {
	a, err := s.one(ctx, v, article)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.remove(tx, a) })
}

func (s *Service) remove(tx *db.Tx, a row) error {
	if err := purge(tx, "?", a.ID); err != nil {
		return err
	}
	if err := sweep(tx, a.Author); err != nil || !a.Live {
		return err
	}
	return s.event(tx, "article.deleted", a, nil)
}

// purge deletes the articles that a query finds.
func purge(tx *db.Tx, query string, arg any) error {
	for _, q := range []string{"DELETE FROM blog_about WHERE article", "DELETE FROM blog_name WHERE article", "DELETE FROM blog_revision WHERE article", "DELETE FROM blog_article WHERE id"} {
		if _, err := tx.Exec(q+" IN ("+query+")", arg); err != nil {
			return err
		}
	}
	return nil
}

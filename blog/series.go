package blog

import (
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Series is a list of articles of one person, in the order in which they belong together.
type Series struct {
	ID       id.ID         `json:"id"`
	Author   access.Person `json:"author"`
	URL      string        `json:"url"` // the address on this site
	Title    string        `json:"title"`
	Heading  string        `json:"heading"` // the title as HTML, with its formulas
	Summary  string        `json:"summary,omitzero"`
	Articles []Article     `json:"articles"` // the public ones, without their texts
}

// Arrangement is a series as its author works on it.
type Arrangement struct {
	ID       id.ID   `json:"id"`
	URL      string  `json:"url"` // nobody can open it until an article in it is public
	Title    string  `json:"title"`
	Heading  string  `json:"heading"`
	Summary  string  `json:"summary,omitzero"`
	Articles []Draft `json:"articles"` // all of them, without their texts
}

// Last is the place of the last article, from 0.
func (a Arrangement) Last() int { return len(a.Articles) - 1 }

// Public says that readers can open the page of the series.
func (a Arrangement) Public() bool {
	return slices.ContainsFunc(a.Articles, func(d Draft) bool { return d.State == Published && !d.Hidden })
}

// SeriesChange has the changes of a series. A field that is nil stays as it is.
type SeriesChange struct {
	Title    *string  `json:"title"` // the address changes with it, and the old one leads to the new one
	Summary  *string  `json:"summary"`
	Articles *[]id.ID `json:"articles"` // the new order. An article that is not there leaves the series, and a series without articles is gone
}

type series struct {
	ID      id.ID
	Author  id.ID
	Name    string
	Title   string
	Summary string
}

const setColumns = "t.id, t.author, t.name, t.title, t.summary"

// MaxParts is the largest number of articles in one series.
const MaxParts = 500

var errNoSeries = errs.New(errs.NotFound, "this series does not exist, or you cannot see it")

// join puts an article at the end of the series with the title that it has now, and makes the series when it is new.
func (s *Service) join(tx *db.Tx, a *row) error {
	a.Series, a.Part = 0, 0
	if a.SeriesTitle == "" {
		return nil
	}
	x := series{ID: s.opt.IDs.Next(), Author: a.Author, Title: a.SeriesTitle}
	k, err := tx.Exec("INSERT INTO blog_series (id, author, name, title, summary) VALUES (?, ?, '', ?, '') ON CONFLICT (author, title) DO NOTHING", x.ID, x.Author, x.Title)
	if err != nil {
		return err
	}
	if k == 0 {
		if a.Series, err = tx.One[id.ID]("SELECT id FROM blog_series WHERE author = ? AND title = ?", x.Author, x.Title); err != nil {
			return err
		}
	} else {
		a.Series = x.ID
		name, err := claim(tx, x.Author, x.ID, doc.Slug(x.Title), false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE blog_series SET name = ? WHERE id = ?", name, x.ID); err != nil {
			return err
		}
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM blog_article WHERE series > 0 AND series = ?", a.Series)
	if err != nil {
		return err
	}
	if n >= MaxParts {
		return errs.Field("series", "a series has at most %d articles", MaxParts)
	}
	last, err := tx.One[int]("SELECT COALESCE(MAX(part), 0) FROM blog_article WHERE series > 0 AND series = ?", a.Series)
	a.Part = last + 1
	return err
}

// sweep deletes the series of a person that have no article.
func sweep(tx *db.Tx, author id.ID) error {
	gone, err := tx.All[id.ID]("SELECT s.id FROM blog_series s WHERE s.author = ? AND NOT EXISTS (SELECT 1 FROM blog_article a WHERE a.series = s.id)", author)
	if err != nil || len(gone) == 0 {
		return err
	}
	if _, err := tx.Exec("DELETE FROM blog_name WHERE article {{in ids}}", db.List(gone)); err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM blog_series WHERE id {{in ids}}", db.List(gone))
	return err
}

// Series returns a series with its public articles. Without one, the series is not public.
func (s *Service) Series(ctx context.Context, v access.Viewer, set id.ID) (Series, error) {
	return s.series(ctx, v, "t.id = ?", set)
}

// NamedSeries returns the series with an address, as /@kim/ten-days-of-rank. A name that the series had before is good too, and then URL of the answer is another one.
func (s *Service) NamedSeries(ctx context.Context, v access.Viewer, handle, name string) (Series, error) {
	found, err := s.opt.People.Handles(ctx, []string{handle})
	if err != nil {
		return Series{}, err
	}
	for _, person := range found {
		return s.series(ctx, v, "t.id IN (SELECT article FROM blog_name WHERE author = ? AND name = ?)", person, name)
	}
	return Series{}, errNoSeries
}

func (s *Service) series(ctx context.Context, v access.Viewer, where string, args ...any) (Series, error) {
	var x series
	var parts []public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if x, err = tx.One[series]("SELECT "+setColumns+" FROM blog_series t WHERE "+where, args...); err != nil {
			return err
		}
		parts, err = s.parts(tx, v, x.ID)
		return err
	})
	if errs.KindOf(err) == errs.NotFound || err == nil && len(parts) == 0 {
		return Series{}, errNoSeries
	}
	if err != nil {
		return Series{}, err
	}
	author, err := s.author(ctx, v, x.Author)
	if errs.KindOf(err) == errs.NotFound {
		err = errNoSeries
	}
	if err != nil {
		return Series{}, err
	}
	out := Series{ID: x.ID, Author: author, URL: address(author.Handle, x.Name), Title: x.Title, Heading: s.heading(x.Title), Summary: x.Summary}
	for _, a := range parts {
		out.Articles = append(out.Articles, a.article(author))
	}
	return out, nil
}

// parts returns the articles of a series that the viewer can see, in their order.
func (s *Service) parts(tx *db.Tx, v access.Viewer, set id.ID) ([]public, error) {
	filter, more := v.Where("t")
	return tx.All[public](selected+short+joined+"t.series > 0 AND t.series = ? AND "+filter+" ORDER BY t.part, t.id", append([]any{set}, more...)...)
}

// author returns the person who wrote something, when the viewer may see it.
func (s *Service) author(ctx context.Context, v access.Viewer, person id.ID) (access.Person, error) {
	if v.SignedIn() && v.User != person {
		blocks, err := s.opt.People.Blocks(ctx, v.User, person)
		if err != nil {
			return access.Person{}, err
		}
		if blocks {
			return access.Person{}, errGone
		}
	}
	people, err := s.opt.People.People(ctx, []id.ID{person})
	if err != nil {
		return access.Person{}, err
	}
	p, ok := people[person]
	if !ok {
		return access.Person{}, errGone
	}
	return p, nil
}

// MySeries returns all series of the viewer without their articles, the newest first.
func (s *Service) MySeries(ctx context.Context, v access.Viewer) ([]Arrangement, error) {
	if !v.SignedIn() {
		return nil, errs.New(errs.SignIn, "sign in to see your articles")
	}
	handle, err := s.handle(ctx, v.User)
	if err != nil {
		return nil, err
	}
	out := []Arrangement{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		for x, err := range tx.Rows[series]("SELECT "+setColumns+" FROM blog_series t WHERE t.author = ? ORDER BY t.id DESC", v.User) {
			if err != nil {
				return err
			}
			out = append(out, s.arranged(x, handle))
		}
		return nil
	})
	return out, err
}

func (s *Service) arranged(x series, handle string) Arrangement {
	return Arrangement{ID: x.ID, URL: address(handle, x.Name), Title: x.Title, Heading: s.heading(x.Title), Summary: x.Summary, Articles: []Draft{}}
}

func (s *Service) mySeries(tx *db.Tx, v access.Viewer, set id.ID) (x series, err error) {
	if v.SignedIn() {
		x, err = tx.One[series]("SELECT "+setColumns+" FROM blog_series t WHERE t.id = ? AND t.author = ?", set, v.User)
	}
	if !v.SignedIn() || errs.KindOf(err) == errs.NotFound {
		err = errNoSeries
	}
	return x, err
}

// Arrangement returns a series of the viewer with all its articles, also the private ones.
func (s *Service) Arrangement(ctx context.Context, v access.Viewer, set id.ID) (Arrangement, error) {
	var x series
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if x, err = s.mySeries(tx, v, set); err != nil {
			return err
		}
		rows, err = tx.All[row]("SELECT "+brief+" FROM blog_article t WHERE t.series > 0 AND t.series = ? ORDER BY t.part, t.id", x.ID)
		return err
	})
	if err != nil {
		return Arrangement{}, err
	}
	handle, err := s.handle(ctx, v.User)
	if err != nil {
		return Arrangement{}, err
	}
	out := s.arranged(x, handle)
	for _, a := range rows {
		out.Articles = append(out.Articles, s.show(a, handle))
	}
	return out, nil
}

// Arrange changes a series of the viewer. Readers see it at once. A series whose last article left does not exist any more, and then the answer has no ID.
func (s *Service) Arrange(ctx context.Context, v access.Viewer, set id.ID, c SeriesChange) (Arrangement, error) {
	var title, summary string
	if c.Title != nil {
		if title = oneLine(*c.Title); doc.Slug(title) == "" {
			return Arrangement{}, errs.Field("title", "a series has a name with a letter or a number in it")
		}
		if err := limit("title", title, MaxTitle); err != nil {
			return Arrangement{}, err
		}
	}
	if c.Summary != nil {
		summary = oneLine(*c.Summary)
		if err := limit("summary", summary, MaxSummary); err != nil {
			return Arrangement{}, err
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Arrangement{}, err
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		x, err := s.mySeries(tx, v, set)
		if err != nil {
			return err
		}
		if c.Title != nil && title != x.Title {
			same, err := tx.One[int]("SELECT COUNT(*) FROM blog_series WHERE author = ? AND title = ?", x.Author, title)
			if err != nil {
				return err
			}
			if same > 0 {
				return errs.Field("title", "another series of yours has this name")
			}
			if x.Name, err = claim(tx, x.Author, x.ID, doc.Slug(title), false); err != nil {
				return err
			}
			x.Title = title
		}
		if c.Summary != nil {
			x.Summary = summary
		}
		if _, err := tx.Exec("UPDATE blog_series SET name = ?, title = ?, summary = ? WHERE id = ?", x.Name, x.Title, x.Summary, x.ID); err != nil {
			return err
		}
		if c.Articles != nil {
			if err := order(tx, x, *c.Articles); err != nil {
				return err
			}
		}
		return sweep(tx, x.Author)
	})
	if err != nil {
		return Arrangement{}, err
	}
	if c.Articles != nil && len(*c.Articles) == 0 {
		return Arrangement{Articles: []Draft{}}, nil
	}
	return s.Arrangement(ctx, v, set)
}

// order gives a series exactly these articles.
func order(tx *db.Tx, x series, list []id.ID) error {
	if len(list) > MaxParts {
		return errs.Field("articles", "a series has at most %d articles", MaxParts)
	}
	if sorted := slices.Sorted(slices.Values(list)); len(slices.Compact(sorted)) != len(list) {
		return errs.Field("articles", "an article is in a series only once")
	}
	if _, err := tx.Exec("UPDATE blog_article SET series = 0, part = 0 WHERE series > 0 AND series = ?", x.ID); err != nil {
		return err
	}
	for i, a := range list {
		k, err := tx.Exec("UPDATE blog_article SET series = ?, part = ? WHERE id = ? AND author = ?", x.ID, i+1, a, x.Author)
		if err != nil {
			return err
		}
		if k == 0 {
			return errGone
		}
	}
	return nil
}

// original is the kind in blog_about for the article that another one is a translation of.
const original = "original"

// translate checks the article that this one is a translation of. All translations of a text belong to the same first text.
func (s *Service) translate(ctx context.Context, a *row) error {
	if a.Origin == 0 {
		return nil
	}
	bad := errs.Field("translation_of", "choose another article of yours that is no translation itself")
	if a.Origin == a.ID {
		return bad
	}
	return s.db.Read(ctx, func(tx *db.Tx) error {
		first, err := tx.One[row]("SELECT "+brief+" FROM blog_article t WHERE t.id = ? AND t.author = ?", a.Origin, a.Author)
		if errs.KindOf(err) == errs.NotFound {
			return bad
		}
		if err != nil {
			return err
		}
		if first.Origin != 0 {
			return bad
		}
		own, err := tx.One[int]("SELECT COUNT(*) FROM blog_article WHERE author = ? AND origin = ?", a.Author, a.ID)
		if err != nil {
			return err
		}
		if own > 0 {
			return errs.Field("translation_of", "this article has translations, so it cannot be one")
		}
		if first.Lang == a.Lang {
			return errs.Field("translation_of", "both articles have the same language")
		}
		return nil
	})
}

// Originals returns the articles of the viewer that an article can be a translation of, the one that was saved last first.
func (s *Service) Originals(ctx context.Context, v access.Viewer, article id.ID) ([]Draft, error) {
	const most = 200 // it is a list in a form
	var out []Draft
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for a, err := range tx.Rows[row]("SELECT "+brief+" FROM blog_article t WHERE t.author = ? AND t.id <> ? AND t.origin = 0 AND t.title <> '' ORDER BY t.saved DESC LIMIT ?", v.User, article, most) {
			if err != nil {
				return err
			}
			out = append(out, s.show(a, ""))
		}
		return nil
	})
	return out, err
}

// around adds to an article what leads to other ones, and its corrections.
func (s *Service) around(ctx context.Context, v access.Viewer, a public, out *Article) error {
	filter, more := v.Where("t")
	return s.db.Read(ctx, func(tx *db.Tx) error {
		for c, err := range tx.Rows[struct {
			Correction string
			At         time.Time
		}]("SELECT correction, at FROM blog_revision WHERE article = ? AND correction <> '' ORDER BY n", a.ID) {
			if err != nil {
				return err
			}
			out.Corrections = append(out.Corrections, Correction{c.Correction, s.heading(c.Correction), c.At})
		}

		first := a.ID
		names, err := tx.All[string]("SELECT name FROM blog_about WHERE article = ? AND kind = ?", a.ID, original)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			if first, err = id.Parse(names[0]); err != nil {
				return err
			}
		}
		others, err := tx.All[public](selected+short+joined+"t.id <> ? AND (t.id = ? OR t.id IN (SELECT article FROM blog_about WHERE kind = ? AND name = ?)) AND "+filter+" ORDER BY r.lang, t.id",
			append([]any{a.ID, first, original, first.String()}, more...)...)
		if err != nil {
			return err
		}
		for _, x := range others {
			out.Translations = append(out.Translations, link(x, out.Author.Handle))
		}

		set, err := tx.All[series]("SELECT "+setColumns+" FROM blog_series t JOIN blog_article a ON a.series = t.id WHERE a.id = ?", a.ID)
		if err != nil || len(set) == 0 {
			return err
		}
		parts, err := s.parts(tx, v, set[0].ID)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(parts, func(x public) bool { return x.ID == a.ID })
		if i < 0 {
			return nil // somebody took it out at this moment
		}
		p := Part{Series: s.heading(set[0].Title), URL: address(out.Author.Handle, set[0].Name), N: i + 1, Of: len(parts)}
		if i > 0 {
			p.Before = new(link(parts[i-1], out.Author.Handle))
		}
		if i+1 < len(parts) {
			p.Next = new(link(parts[i+1], out.Author.Handle))
		}
		out.Part = &p
		return nil
	})
}

func link(a public, handle string) Link {
	return Link{Title: a.Title, Heading: a.Heading, URL: address(handle, a.Name), Lang: a.Lang}
}

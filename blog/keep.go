package blog

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/ref"
)

// Jobs has the work that publishes the scheduled articles.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "blog.publish", When: job.Every(time.Minute), Run: s.Due}}
}

// Kinds returns the kind of an article.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Article} }

// Resolve returns the cards of public articles.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out, names := map[ref.Ref]ref.Card{}, map[id.ID]ref.Ref{}
	var ids []id.ID
	for _, r := range refs {
		if x, ok := r.ID(); ok && r.Kind == ref.Article {
			names[x] = r
			ids = append(ids, x)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	l, err := s.list(ctx, v, 0, "t.aud = 2 AND t.id {{in ids}}", db.List(ids))
	if err != nil {
		return nil, err
	}
	for _, a := range l.Articles {
		out[names[a.ID]] = card(names[a.ID], a)
	}
	return out, nil
}

func card(r ref.Ref, a Article) ref.Card {
	return ref.Card{Ref: r, Title: a.Title, Subtitle: "@" + a.Author.Handle, URL: a.URL, Author: a.Author.ID, Helps: true}
}

// find reads the public text of a reference. There is no filter for a viewer.
func (s *Service) find(tx *db.Tx, object ref.Ref) (public, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Article {
		return public{}, errGone
	}
	list, err := tx.All[public](selected+revision+joined+"t.id = ?", x)
	if err != nil {
		return public{}, err
	}
	if len(list) == 0 {
		return public{}, errGone
	}
	return list[0], nil
}

// Copy returns the card and the public text of an article for a report to the moderators. There is no filter for a viewer.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (ref.Card, string, error) {
	var a public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		a, err = s.find(tx, object)
		return err
	})
	if err != nil {
		return ref.Card{}, "", err
	}
	people, err := s.opt.People.People(ctx, []id.ID{a.Author})
	if err != nil {
		return ref.Card{}, "", err
	}
	author, ok := people[a.Author]
	if !ok {
		author.ID = a.Author
	}
	return card(object, a.article(author)), "# " + a.Title + "\n\n" + a.Body, nil
}

// Inspect returns an article as its author sees it. It is for a moderator with a report, and the caller must check that.
func (s *Service) Inspect(ctx context.Context, lang string, article id.ID) (Article, error) {
	var a public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		a, err = s.find(tx, ref.Of(ref.Article, article))
		return err
	})
	if err != nil {
		return Article{}, err
	}
	return s.Read(ctx, access.Viewer{User: a.Author, Lang: lang}, article)
}

// Hide hides an article from everybody but its author, or shows it again. What the author publishes while it is hidden is hidden too.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	a, err := s.find(tx, object)
	if err != nil || a.Hidden == hide {
		return err
	}
	a.Audience = access.Everybody
	if hide {
		a.Audience = access.Audience{}
	}
	if _, err := tx.Exec("UPDATE blog_article SET hidden = ?, aud = ?, aud_id = ? WHERE id = ?", hide, a.Level, a.Space, a.ID); err != nil {
		return err
	}
	// Other features keep a copy of the audience. The event brings the new one to them.
	return s.event(tx, "article.edited", row{ID: a.ID, Author: a.Author, Audience: a.Audience, Published: a.Published}, s.mentions(a.fields))
}

// Remove deletes an article for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	a, err := s.find(tx, object)
	if err != nil {
		return err
	}
	return s.remove(tx, row{ID: a.ID, Author: a.Author, Live: true, Published: a.Published})
}

// file returns a text as a Markdown file.
func file(a row, f fields, address string) string {
	var b strings.Builder
	line := func(key, value string) {
		if value != "" {
			b.WriteString(key + ": " + strconv.Quote(value) + "\n")
		}
	}
	b.WriteString("---\n")
	line("title", f.Title)
	line("summary", f.Summary)
	line("learn3", a.ID.String())
	line("slug", address)
	line("lang", f.Lang)
	line("licence", f.Licence)
	line("canonical", f.Canonical)
	line("series", a.SeriesTitle)
	if a.Origin != 0 {
		line("translation_of", a.Origin.String())
	}
	if list := strings.Fields(f.About); len(list) > 0 {
		b.WriteString("about: [\"" + strings.Join(list, "\", \"") + "\"]\n")
	}
	if a.Published != 0 {
		b.WriteString("published: " + a.Published.Time().Format(time.RFC3339) + "\n")
	}
	b.WriteString("---\n\n" + f.Body + "\n")
	return b.String()
}

// Export writes each article as a Markdown file with the text that readers see. A text that is not public is in the folder drafts. All texts that were public are in one JSON file.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type old struct {
		Article id.ID  `json:"article"`
		N       int    `json:"n"`
		Title   string `json:"title"`
		Summary string `json:"summary,omitzero"`
		Text    string `json:"text"`

		Correction string    `json:"correction,omitzero"`
		At         time.Time `json:"at"`
	}
	type set struct {
		Title    string  `json:"title"`
		Name     string  `json:"name"`
		Summary  string  `json:"summary,omitzero"`
		Articles []id.ID `json:"articles"`
	}
	type revised struct {
		Article id.ID
		N       int
		fields
		Correction string
		At         time.Time
	}
	olds, last, sets := []old{}, map[id.ID]fields{}, []set{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[revised]("SELECT t.article, t.n, "+written+", t.correction, t.at FROM blog_revision t JOIN blog_article a ON a.id = t.article WHERE a.author = ? ORDER BY t.article, t.n", person) {
			if err != nil {
				return err
			}
			olds = append(olds, old{r.Article, r.N, r.Title, r.Summary, r.Body, r.Correction, r.At})
			last[r.Article] = r.fields
		}
		for a, err := range tx.Rows[row]("SELECT "+columns+" FROM blog_article t WHERE t.author = ? ORDER BY t.id", person) {
			if err != nil {
				return err
			}
			if a.Live {
				if err := f.Text(a.Name+".md", file(a, last[a.ID], a.Name)); err != nil {
					return err
				}
			}
			if !a.Live || a.Changed {
				if err := f.Text("drafts/"+a.ID.String()+".md", file(a, a.fields, a.Slug)); err != nil {
					return err
				}
			}
		}
		list, err := tx.All[series]("SELECT t.id, t.author, t.name, t.title, t.summary FROM blog_series t WHERE t.author = ? ORDER BY t.id", person)
		if err != nil {
			return err
		}
		for _, x := range list {
			ids, err := tx.All[id.ID]("SELECT id FROM blog_article WHERE series > 0 AND series = ? ORDER BY part, id", x.ID)
			if err != nil {
				return err
			}
			sets = append(sets, set{x.Title, x.Name, x.Summary, ids})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(sets) > 0 {
		if err := f.JSON("series.json", sets); err != nil {
			return err
		}
	}
	return f.JSON("revisions.json", olds)
}

// Erase deletes the articles and the series of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	if err := purge(tx, "SELECT id FROM blog_article WHERE author = ?", person); err != nil {
		return err
	}
	return sweep(tx, person)
}

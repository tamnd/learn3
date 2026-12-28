package blog

import (
	"context"
	"maps"
	"math"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Read returns a public article.
func (s *Service) Read(ctx context.Context, v access.Viewer, article id.ID) (Article, error) {
	return s.read(ctx, v, "t.id = ?", article)
}

// Named returns the public article with an address, as /@kim/rank. A name that the article had before is good too, and then Slug of the answer is another one.
func (s *Service) Named(ctx context.Context, v access.Viewer, handle, name string) (Article, error) {
	found, err := s.opt.People.Handles(ctx, []string{handle})
	if err != nil {
		return Article{}, err
	}
	for _, person := range found {
		return s.read(ctx, v, "t.id IN (SELECT article FROM blog_name WHERE author = ? AND name = ?)", person, name)
	}
	return Article{}, errGone
}

func (s *Service) read(ctx context.Context, v access.Viewer, where string, args ...any) (Article, error) {
	filter, more := v.Where("t")
	var list []public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[public](selected+revision+joined+where+" AND "+filter, append(args, more...)...)
		return err
	})
	if err != nil {
		return Article{}, err
	}
	if len(list) == 0 {
		return Article{}, errGone
	}
	a := list[0]
	author, err := s.author(ctx, v, a.Author)
	if err != nil {
		return Article{}, err
	}
	s.renew(&a)
	out := a.article(author)
	return out, s.around(ctx, v, a, &out)
}

// renew makes the HTML again when it is from an old version of the program.
func (s *Service) renew(a *public) {
	if a.HTMLVersion != doc.Version {
		d := s.parse(a.Body)
		a.HTML, _ = s.html.Render(d)
		a.Heading, a.Start = s.heading(a.Title), s.html.Start(d, startLength)
	}
}

// Whole puts the texts into the articles of a list, which come without them. It is for a feed.
func (s *Service) Whole(ctx context.Context, articles []Article) error {
	ids := make([]id.ID, len(articles))
	for i, a := range articles {
		ids[i] = a.ID
	}
	texts := map[id.ID]public{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for a, err := range tx.Rows[public](selected+revision+joined+"t.id {{in ids}}", db.List(ids)) {
			if err != nil {
				return err
			}
			texts[a.ID] = a
		}
		return nil
	})
	for i := range articles {
		a := &articles[i]
		if text, ok := texts[a.ID]; ok {
			s.renew(&text)
			a.Text, a.HTML, a.Heading, a.Start = text.Body, text.HTML, text.Heading, text.Start
		}
	}
	return err
}

// All returns the articles that everybody can see. Before is zero for the first part, and then it is Next of the part before.
func (s *Service) All(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	return s.list(ctx, v, before, "t.aud = 2")
}

// By returns the articles of a person.
func (s *Service) By(ctx context.Context, v access.Viewer, person, before id.ID) (List, error) {
	return s.list(ctx, v, before, "t.aud = 2 AND t.author = ?", person)
}

// Followed returns the articles of the viewer and of the people whom the viewer follows.
func (s *Service) Followed(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	if !v.SignedIn() {
		return List{Articles: []Article{}}, errs.New(errs.SignIn, "sign in to see the articles of the people you follow")
	}
	people := []id.ID{v.User}
	if s.opt.Follows != nil {
		more, err := s.opt.Follows(ctx, v.User)
		if err != nil {
			return List{Articles: []Article{}}, err
		}
		people = append(people, more...)
	}
	return s.list(ctx, v, before, "t.aud = 2 AND t.author {{in ids}}", db.List(people))
}

// About returns the articles with a tag in their text, or the ones that explain a concept.
func (s *Service) About(ctx context.Context, v access.Viewer, thing ref.Ref, before id.ID) (List, error) {
	names := []ref.Ref{thing}
	if t, ok := doc.Tag(thing.Key); ok && thing.Kind == ref.Tag {
		names[0] = t
	}
	if s.opt.Names != nil {
		var err error
		if names, err = s.opt.Names(ctx, names[0]); err != nil {
			return List{Articles: []Article{}}, err
		}
	}
	keys := make([]string, len(names))
	for i, r := range names {
		keys[i] = r.Key
	}
	return s.list(ctx, v, before, "t.aud = 2 AND t.id IN (SELECT article FROM blog_about WHERE kind = ? AND name {{in texts}})", string(thing.Kind), db.List(keys))
}

// Some returns the public articles among some ids, at most PageSize of them.
func (s *Service) Some(ctx context.Context, v access.Viewer, articles []id.ID) ([]Article, error) {
	l, err := s.list(ctx, v, 0, "t.aud = 2 AND t.id {{in ids}}", db.List(articles))
	return l.Articles, err
}

// Writer returns the person with a handle.
func (s *Service) Writer(ctx context.Context, handle string) (access.Person, error) {
	found, err := s.opt.People.Handles(ctx, []string{handle})
	if err != nil {
		return access.Person{}, err
	}
	people, err := s.opt.People.People(ctx, slices.Collect(maps.Values(found)))
	if err != nil {
		return access.Person{}, err
	}
	for _, p := range people {
		return p, nil
	}
	return access.Person{}, errs.New(errs.NotFound, "there is no person with this name")
}

// Offer returns the concepts that an article can explain: the ones that the author chose, and then the ones that the text has links to. A card has the reference as the article writes it, which can be an old name.
func (s *Service) Offer(ctx context.Context, v access.Viewer, a Draft) ([]ref.Card, error) {
	refs := slices.Clone(a.About)
	for _, r := range s.parse(a.Text).Refs() {
		if r.Kind == ref.Concept && !slices.Contains(refs, r) {
			refs = append(refs, r)
		}
	}
	return s.Concepts(ctx, v, refs)
}

// Concepts returns the cards of the concepts that an article explains, in the same order. One that is not in a book now has no card.
func (s *Service) Concepts(ctx context.Context, v access.Viewer, refs []ref.Ref) ([]ref.Card, error) {
	if s.opt.Cards == nil || len(refs) == 0 {
		return nil, nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), refs)
	if err != nil {
		return nil, err
	}
	var out []ref.Card
	for _, r := range refs {
		if c, ok := cards[r]; ok {
			c.Ref = r
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *Service) list(ctx context.Context, v access.Viewer, before id.ID, where string, args ...any) (List, error) {
	l := List{Articles: []Article{}}
	hidden := []id.ID{}
	if v.SignedIn() {
		list, err := s.opt.People.Hidden(ctx, v.User)
		if err != nil {
			return l, err
		}
		hidden = append(hidden, list...)
	}
	if before == 0 {
		before = math.MaxInt64
	}
	var rows []public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[public](selected+short+joined+where+" AND t.published < ? AND NOT (t.author {{in ids}}) ORDER BY t.published DESC LIMIT ?", append(args, before, db.List(hidden), PageSize+1)...)
		return err
	})
	if err != nil {
		return l, err
	}
	if len(rows) > PageSize {
		rows = rows[:PageSize]
		l.Next = rows[PageSize-1].Published
	}
	authors := make([]id.ID, len(rows))
	for i, a := range rows {
		authors[i] = a.Author
	}
	people, err := s.opt.People.People(ctx, authors)
	if err != nil {
		return l, err
	}
	for _, a := range rows {
		if author, ok := people[a.Author]; ok {
			l.Articles = append(l.Articles, a.article(author))
		}
	}
	return l, nil
}

// Finish puts the titles and the addresses into the HTML of articles.
func (s *Service) Finish(ctx context.Context, v access.Viewer, view doc.View, articles ...*Article) error {
	var texts []*string
	for _, a := range articles {
		texts = append(texts, &a.Heading, &a.Start, &a.HTML)
	}
	return s.finish(ctx, v, view, texts...)
}

// FinishDrafts is Finish for the articles of the viewer.
func (s *Service) FinishDrafts(ctx context.Context, v access.Viewer, view doc.View, drafts ...*Draft) error {
	var texts []*string
	for _, a := range drafts {
		texts = append(texts, &a.Heading, &a.Start)
	}
	return s.finish(ctx, v, view, texts...)
}

func (s *Service) finish(ctx context.Context, v access.Viewer, view doc.View, texts ...*string) error {
	return doc.Finish(access.With(ctx, v), s.opt.Cards, view, texts...)
}

// Preview returns the HTML of a text that is not public yet.
func (s *Service) Preview(ctx context.Context, v access.Viewer, view doc.View, text string) (string, error) {
	text = clean(text)
	if err := limit("text", text, MaxText); err != nil {
		return "", err
	}
	html, _ := s.html.Render(s.parse(text))
	return html, s.finish(ctx, v, view, &html)
}

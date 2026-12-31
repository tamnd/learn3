package full

import (
	"context"
	"html/template"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/blog/blogweb"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/ui"
)

// between puts the questions and the articles between the posts of a timeline.
type between struct {
	follows  func(ctx context.Context, person id.ID) ([]id.ID, error)
	asked    *discuss.Service // nil when the site does not have it
	asks     *discussweb.Web
	articles *blog.Service // the same
	blog     *blogweb.Web
}

// find returns the questions and the articles before a time.
func (b between) find(r *http.Request, following bool, before id.ID) (list []postweb.Thing, next id.ID, err error) {
	ctx, v := r.Context(), access.From(r.Context())
	if b.asked != nil {
		var people []id.ID // of everybody
		if following {
			if people, err = b.follows(ctx, v.User); err != nil {
				return nil, 0, err
			}
			people = append(people, v.User)
		}
		page, err := b.asked.Newest(ctx, v, people, before)
		if err != nil {
			return nil, 0, err
		}
		shown, err := b.asks.Each(r, page.Threads)
		if err != nil {
			return nil, 0, err
		}
		for _, t := range page.Threads {
			list = append(list, postweb.Thing{Order: t.ID, By: t.Author.ID, Other: shown[t.ID]})
		}
		next = page.Next
	}
	if b.articles != nil {
		all := b.articles.All
		if following {
			all = b.articles.Followed
		}
		page, err := all(ctx, v, before)
		if err != nil {
			return nil, 0, err
		}
		shown, err := b.blog.Each(r, page.Articles)
		if err != nil {
			return nil, 0, err
		}
		for _, a := range page.Articles {
			list = append(list, postweb.Thing{Order: a.Order, By: a.Author.ID, Other: shown[a.ID]})
		}
		next = max(next, page.Next)
	}
	return list, next, nil
}

// The numbers of people and of books that the empty timeline looks at.
const (
	meetPeople = 5
	meetBooks  = 3
)

// readers finds the people who write in public about the books that a person reads. What a person reads is private, so a person is here only because of what they wrote.
type readers struct {
	reached
	web      *ui.Web
	tags     *tag.Service
	accounts *account.Service
	kinds    []ref.Kind // the things that people write
}

type reader struct {
	access.Person
	Book ref.Card
}

// find returns the people as HTML, the ones who wrote last first. It is empty when there are none.
func (x readers) find(r *http.Request) (template.HTML, error) {
	ctx, v := r.Context(), access.From(r.Context())
	done, err := x.known.Sections(ctx, v)
	if err != nil {
		return "", err
	}
	sections := make([]ref.Ref, len(done))
	for i, d := range done {
		sections[i] = d.Section
	}
	books, err := x.content.Reading(ctx, sections)
	if err != nil || len(books) == 0 {
		return "", err
	}
	book, about, names := map[ref.Ref]ref.Ref{}, []ref.Ref{}, []ref.Ref{}
	for _, b := range books[:min(meetBooks, len(books))] {
		f, e, err := present(ctx, x.content, b.Volume, noSection)
		if err != nil {
			return "", err
		}
		names = append(names, b.Volume)
		for _, s := range library.Sections(e.Volume(f.Name)) {
			about = append(about, of(ref.Section, e.Info.Subject, s.Path))
		}
		about = append(about, b.Volume)
		for _, a := range about {
			if book[a].IsZero() {
				book[a] = b.Volume
			}
		}
	}
	olds, err := x.content.Olds(ctx, about...)
	if err != nil {
		return "", err
	}
	about = about[:0]
	for old, now := range olds {
		about, book[old] = append(about, old), book[now]
	}
	wrote, _, err := x.tags.Public(ctx, v, about, x.kinds, 0)
	if err != nil || len(wrote) == 0 {
		return "", err
	}
	known, err := x.accounts.Following(ctx, v.User)
	if err != nil {
		return "", err
	}
	asked, _, err := x.accounts.List(ctx, v.User, account.Asked, 0)
	if err != nil {
		return "", err
	}
	for _, p := range asked {
		known = append(known, p.ID)
	}
	var ids []id.ID
	first := map[id.ID]ref.Ref{}
	for _, u := range wrote {
		if len(ids) < meetPeople && !slices.Contains(known, u.Author) && !slices.Contains(ids, u.Author) {
			ids, first[u.Author] = append(ids, u.Author), book[u.About[0]]
		}
	}
	people, err := x.accounts.People(ctx, ids)
	if err != nil {
		return "", err
	}
	cards, err := x.cards(ctx, names)
	if err != nil {
		return "", err
	}
	var list []reader
	for _, p := range ids {
		if one, ok := people[p]; ok {
			list = append(list, reader{one, cards[first[p]]})
		}
	}
	if len(list) == 0 {
		return "", nil
	}
	return x.web.Form(r, "readers", list)
}

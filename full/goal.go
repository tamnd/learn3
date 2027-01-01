package full

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/rhythm"
)

// together joins the goal of a group with the books, the sections that its people read, and their days. The last one is nil when the site does not count days.
type together struct {
	books *libraryweb.Web
	known *progress.Service
	days  *rhythm.Service
}

func front(b libraryweb.Book) groupweb.Book {
	return groupweb.Book{Ref: b.Ref, URL: b.URL, Name: b.Name.HTML, Cover: b.Cover}
}

func fronts(list []libraryweb.Book) (out []groupweb.Book) {
	for _, b := range list {
		out = append(out, front(b))
	}
	return out
}

func (x together) Shelves(r *http.Request) (now []groupweb.Book, all []groupweb.Shelf, err error) {
	books, err := x.books.Reader(r)
	if err != nil {
		return nil, nil, err
	}
	open, shelves, err := books.Shelves()
	for _, s := range shelves {
		all = append(all, groupweb.Shelf{Name: s.Name.HTML, Books: fronts(s.Books)})
	}
	return fronts(open), all, err
}

func lessons(c libraryweb.Contents) groupweb.Chapter {
	out := groupweb.Chapter{Thing: c.First, Number: c.Number, Name: c.Name.HTML, Plain: c.Name.Plain, Book: front(c.Book)}
	for _, s := range c.Steps {
		out.Steps = append(out.Steps, groupweb.Step{Ref: s.Ref(), URL: s.URL, Number: s.Number, Title: s.Name.Plain})
	}
	return out
}

func (x together) Chapters(r *http.Request, book ref.Ref) (out []groupweb.Chapter, err error) {
	books, err := x.books.Reader(r)
	if err != nil {
		return nil, err
	}
	list, err := books.Chapters(book)
	for _, c := range list {
		out = append(out, lessons(c))
	}
	return out, err
}

func (x together) Chapter(r *http.Request, section ref.Ref) (groupweb.Chapter, bool, error) {
	books, err := x.books.Reader(r)
	if err != nil {
		return groupweb.Chapter{}, false, err
	}
	c, ok, err := books.Chapter(section)
	return lessons(c), ok, err
}

func (x together) Read(ctx context.Context, people []id.ID, sections []ref.Ref) ([]groupweb.Mark, error) {
	list, err := x.known.Together(ctx, people, sections...)
	out := make([]groupweb.Mark, len(list))
	for i, m := range list {
		out[i] = groupweb.Mark{Person: m.Person, Section: m.Section}
	}
	return out, err
}

func (x together) Days(ctx context.Context, people []id.ID, first, last day.Day) (map[id.ID][]day.Day, error) {
	if x.days == nil {
		return nil, nil
	}
	return x.days.Together(ctx, people, first, last)
}

package libraryweb

import (
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/ref"
)

// This file has the chapters of the books for people who read one together.

// Shelf is the books of one part of a subject.
type Shelf struct {
	Name  Name
	Books []Book
}

// Shelves returns the books that the viewer reads now, the last one first, and all books by shelf.
func (x Reader) Shelves() (now []Book, all []Shelf, err error) {
	for _, r := range x.p.open() {
		b, err := x.all.in(r.Volume.Subject())
		if err != nil {
			return nil, nil, err
		}
		if v := b.Volume(r.Volume.Key[len(r.Volume.Subject())+1:]); v != nil {
			now = append(now, b.link(v, x.p))
		}
	}
	for _, subject := range x.a.s.Subjects() {
		b, err := x.all.in(subject)
		if errs.KindOf(err) == errs.NotFound {
			continue // the site has no pack for it
		}
		if err != nil {
			return nil, nil, err
		}
		for _, s := range b.Shelves {
			one := Shelf{Name: b.name(s.Title)}
			for _, code := range s.Volumes {
				if v := b.Volume(code); v != nil {
					one.Books = append(one.Books, b.link(v, x.p))
				}
			}
			if len(one.Books) > 0 {
				all = append(all, one)
			}
		}
	}
	return now, all, nil
}

// Contents is a chapter with its numbered sections.
type Contents struct {
	First  ref.Ref // the first page, which stands for the chapter
	URL    string  // of the first page
	Number string
	Name   Name
	Book   Book
	Steps  []Link
}

// Chapters returns the chapters of a book that have numbered sections.
func (x Reader) Chapters(book ref.Ref) (list []Contents, err error) {
	none := errs.New(errs.NotFound, "there is no such volume")
	if book.Kind != ref.Volume {
		return nil, none
	}
	found, err := x.a.s.Find(x.r.Context(), []ref.Ref{book}, "")
	if err != nil {
		return nil, err
	}
	f, ok := found[book]
	if !ok || f.Gone != "" {
		return nil, none
	}
	b, err := x.all.in(f.Ref.Subject())
	if err != nil {
		return nil, err
	}
	v := b.Volume(f.Name)
	for i := range v.Chapters {
		if c := b.whole(library.Place{Volume: v, Chapter: &v.Chapters[i]}, x.p); len(c.Steps) > 0 {
			list = append(list, c)
		}
	}
	return list, nil
}

// Chapter returns the chapter of a section. The second result is false when no book has the section now.
func (x Reader) Chapter(section ref.Ref) (Contents, bool, error) {
	found, err := x.a.s.Find(x.r.Context(), []ref.Ref{section}, "")
	if err != nil {
		return Contents{}, false, err
	}
	f, ok := found[section]
	if !ok || f.Gone != "" || f.Ref.Kind != ref.Section {
		return Contents{}, false, nil
	}
	b, err := x.all.in(f.Ref.Subject())
	if err != nil {
		return Contents{}, false, err
	}
	at, ok := b.Section(f.Name)
	if !ok {
		return Contents{}, false, nil
	}
	return b.whole(at, x.p), true, nil
}

func (b *book) whole(at library.Place, p reader) Contents {
	c := at.Chapter
	out := Contents{Number: c.Number, Name: b.name(c.Title), Book: b.link(at.Volume, p)}
	if len(c.Sections) > 0 {
		out.First, out.URL = b.ref(ref.Section, c.Sections[0].Path), b.url(c.Sections[0].Path)
	}
	for _, s := range library.Steps(c) {
		out.Steps = append(out.Steps, b.section(s, ""))
	}
	return out
}

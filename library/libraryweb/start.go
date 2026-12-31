package libraryweb

import (
	"slices"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/ref"
)

// This file has the books for a person who starts, and the chapters where they can begin.

// schoolLevels are the levels of the books for a school, in their order.
var schoolLevels = []string{"elementary", "middle", "high"}

// Group is the books of one level.
type Group struct {
	Level string // as in the pack
	Books []Book
}

// First returns the books to start with. The first list has the books of the first year, and the groups have the books for a school. When the packs have none of them, the list has the books that the viewer can read now.
func (x Reader) First() (books []Book, school []Group, err error) {
	var ready []Book
	groups := map[string][]Book{}
	for _, subject := range x.a.s.Subjects() {
		b, err := x.all.in(subject)
		if errs.KindOf(err) == errs.NotFound {
			continue // the site has no pack for it
		}
		if err != nil {
			return nil, nil, err
		}
		for _, s := range b.Shelves {
			for _, code := range s.Volumes {
				v := b.Volume(code)
				if v == nil {
					continue
				}
				if slices.Contains(schoolLevels, v.Level) {
					groups[v.Level] = append(groups[v.Level], b.link(v, x.p))
				} else if v.Year == 1 {
					books = append(books, b.link(v, x.p))
				}
			}
		}
		ready = append(ready, b.ready(x.p)...)
	}
	for _, level := range schoolLevels {
		if list := groups[level]; len(list) > 0 {
			school = append(school, Group{level, list})
		}
	}
	if len(books) == 0 && len(school) == 0 {
		books = ready[:min(fewBooks, len(ready))]
	}
	return books, school, nil
}

// Chapter is a chapter with numbers, for a person who chooses where they begin.
type Chapter struct {
	Number string
	Name   Name
	Terms  []Name    // the first concepts that it defines
	More   bool      // it defines more of them
	All    []ref.Ref // all concepts that it defines
	Known  bool      // the viewer knows all of them already
}

// Start is a book for a person who begins it.
type Start struct {
	Book     Book
	Needs    []Book // the books before it that the viewer did not read to the end
	Chapters []Chapter
}

// fewTerms is how many concepts of a chapter Start names.
const fewTerms = 4

// Start returns the chapters of a book, and the books that it builds on.
func (x Reader) Start(subject, code string) (d Start, err error) {
	b, err := x.all.in(subject)
	if err != nil {
		return d, err
	}
	v := b.Volume(code)
	if v == nil {
		return d, errs.New(errs.NotFound, "there is no such volume")
	}
	d.Book = b.link(v, x.p)
	for _, code := range v.Needs {
		if n := b.Volume(code); n != nil && !x.met(b, code) {
			d.Needs = append(d.Needs, b.link(n, x.p))
		}
	}
	for i := range v.Chapters {
		c := &v.Chapters[i]
		if len(library.Steps(c)) == 0 {
			continue
		}
		list := b.defines(c)
		one := Chapter{Number: c.Number, Name: b.name(c.Title), More: len(list) > fewTerms, Known: len(list) > 0}
		for j, id := range list {
			concept := b.ref(ref.Concept, id)
			one.All, one.Known = append(one.All, concept), one.Known && x.p.Knows[concept]
			if j < fewTerms {
				one.Terms = append(one.Terms, b.name(b.Concept(id).Term))
			}
		}
		d.Chapters = append(d.Chapters, one)
	}
	return d, nil
}

// met says whether the viewer read a book to the end, learned it, or knows most of what it defines.
func (x Reader) met(b *book, code string) bool {
	book := b.ref(ref.Volume, code)
	if read := x.p.begun[book]; x.p.learned[book] || read.All > 0 && read.Read == read.All {
		return true
	}
	all, met := 0, 0
	for i := range b.Volume(code).Chapters {
		for _, id := range b.defines(&b.Volume(code).Chapters[i]) {
			if all++; x.p.Knows[b.ref(ref.Concept, id)] {
				met++
			}
		}
	}
	return all > 0 && 10*met >= enough*all
}

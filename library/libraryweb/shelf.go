package libraryweb

import (
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// This file has the parts for the pages of other features about the books of the viewer.

// How many books the page Learn has with all their tiles, and how many books it names to go on with.
const (
	openBooks = 4
	nextBooks = 3
)

// books finds the books of one request, each edition once.
type books struct {
	a    *Web
	r    *http.Request
	have map[string]*book
}

func (a *Web) books(r *http.Request) books { return books{a, r, map[string]*book{}} }

func (x books) in(subject string) (*book, error) {
	if b := x.have[subject]; b != nil {
		return b, nil
	}
	e, err := x.a.s.Current(x.r.Context(), subject)
	if err != nil {
		return nil, err
	}
	b := &book{e, x.a, x.a.u.Lang(x.r)}
	x.have[subject] = b
	return b, nil
}

type readingData struct {
	contents
	URL    string
	Name   Name
	Others []bookLink
}

// Reading returns the book that the viewer reads now, with its chapters, and the other books that they began. It is empty for a person who reads nothing. A learned book is not there.
func (a *Web) Reading(r *http.Request) (template.HTML, error) {
	p, err := a.reader(r)
	if err != nil {
		return "", err
	}
	list := p.open()
	if len(list) == 0 {
		return "", nil
	}
	// The book of the last section is the one that they read now, but not when they read it to the end and another one is open.
	now, d, all := max(0, slices.IndexFunc(list, func(x library.Reading) bool { return !x.Next.IsZero() })), readingData{}, a.books(r)
	for i, x := range list {
		subject, code, _ := strings.Cut(x.Volume.Key, "/")
		b, err := all.in(subject)
		if err != nil {
			return "", err
		}
		v := b.Volume(code)
		link := b.link(v, p)
		if i != now {
			d.Others = append(d.Others, link)
			continue
		}
		if d.contents, err = a.contents(r, b, v, x); err != nil {
			return "", err
		}
		d.Chapters = slices.DeleteFunc(d.Chapters, func(p part) bool { return len(p.Steps) == 0 })
		for i := range d.Chapters {
			d.Chapters[i].Open = false // this page is about the whole book, and the button leads to the next section
		}
		d.URL, d.Name = link.URL, link.Name
	}
	return a.web.Part(r, "reading", d)
}

// openBook is a book that the viewer reads, with all its tiles.
type openBook struct {
	contents
	URL        string
	Name       Name
	Cover      ui.Cover
	Hours, Min int // for the sections that they did not read
	Want       template.HTML
}

// Learning returns the books that the viewer reads now, the last one first. It is empty when there is none.
func (a *Web) Learning(r *http.Request) (template.HTML, error) {
	p, err := a.reader(r)
	if err != nil {
		return "", err
	}
	var d struct {
		Open   []openBook
		Others []bookLink
	}
	all := a.books(r)
	for _, x := range p.open() {
		subject, code, _ := strings.Cut(x.Volume.Key, "/")
		b, err := all.in(subject)
		if err != nil {
			return "", err
		}
		v := b.Volume(code)
		link := b.link(v, p)
		if len(d.Open) == openBooks {
			d.Others = append(d.Others, link)
			continue
		}
		link.Cover.Part = 0 // the tiles say it
		o := openBook{URL: link.URL, Name: link.Name, Cover: link.Cover}
		if o.contents, err = a.contents(r, b, v, x); err != nil {
			return "", err
		}
		o.Hours, o.Min = hours(o.Left)
		if a.opt.Want != nil {
			if o.Want, _, err = a.opt.Want(r, x.Volume, true, x.Read == x.All); err != nil {
				return "", err
			}
		}
		d.Open = append(d.Open, o)
	}
	if len(d.Open) == 0 {
		return "", nil
	}
	return a.web.Part(r, "learning", d)
}

// Next returns a few books that the viewer can read now. For a person who read nothing, these are the books to start with. It is empty when there is none.
func (a *Web) Next(r *http.Request) (template.HTML, error) {
	p, err := a.reader(r)
	if err != nil {
		return "", err
	}
	var d struct {
		New   bool
		Books []bookLink
	}
	d.New = p.new()
	all := a.books(r)
	for _, subject := range a.s.Subjects() {
		b, err := all.in(subject)
		if errs.KindOf(err) == errs.NotFound {
			continue // the site has no pack for it
		}
		if err != nil {
			return "", err
		}
		d.Books = append(d.Books, b.ready(p)...)
	}
	if len(d.Books) == 0 {
		return "", nil
	}
	d.Books = d.Books[:min(nextBooks, len(d.Books))]
	return a.web.Part(r, "next", d)
}

// Covers returns the covers of the books that some things are in, as a section or a concept. A thing that is in no book is absent.
func (a *Web) Covers(r *http.Request, things []ref.Ref) (map[ref.Ref]ui.Cover, error) {
	p, err := a.reader(r)
	if err != nil {
		return nil, err
	}
	found, err := a.s.Find(r.Context(), things, a.u.Lang(r))
	if err != nil {
		return nil, err
	}
	out, all := make(map[ref.Ref]ui.Cover, len(found)), a.books(r)
	for x, f := range found {
		if f.Gone != "" {
			continue
		}
		b, err := all.in(f.Ref.Subject())
		if err != nil {
			return nil, err
		}
		v := b.Volume(f.Name)
		if x.Kind != ref.Volume {
			section := f.Name
			switch x.Kind {
			case ref.Concept:
				c := b.Concept(f.Name)
				if section = c.Home; section == "" {
					section = c.FirstMet
				}
				v = b.Volume(section)
			case ref.Exercise, ref.Statement:
				i, err := a.s.Item(r.Context(), b.Edition, f.Name)
				if err != nil {
					return nil, err
				}
				section = i.Section
			}
			if at, ok := b.Section(section); ok {
				v = at.Volume
			}
		}
		if v != nil {
			out[x] = b.link(v, p).Cover
		}
	}
	return out, nil
}

// want returns the button to put a thing on the list of the viewer.
func (a *Web) want(r *http.Request, thing ref.Ref, begun bool) (template.HTML, error) {
	if a.opt.Want == nil {
		return "", nil
	}
	button, _, err := a.opt.Want(r, thing, begun, false)
	return button, err
}

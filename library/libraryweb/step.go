package libraryweb

import (
	"html/template"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// This file says what a person can do next in the books, for a page that plans their day.

// anExercise is how many minutes a person needs for an exercise, about. It is a choice, and nobody measured it.
const anExercise = 5

// Step is a section to read, or an exercise or a concept to work on, with what a page needs to invite a person.
type Step struct {
	Of      ref.Ref  // what the step came from, as a book
	Kind    ref.Kind // of the thing to do: Section, Exercise or Concept
	URL     string
	Number  string // of the section, or empty
	Name    Name
	Section ref.Ref // that it is in
	Done    bool    // the viewer read this section already

	BookURL string
	Cover   ui.Cover // with the title of the book

	Chapter   string // the number
	Tiles     string // of the chapter, for the template function "tiles"
	Read, All int    // the sections of the chapter
	Minutes   int
	New       int // the concepts that the viewer meets there for the first time
}

// Reader answers what the viewer of one request can do next.
type Reader struct {
	a   *Web
	r   *http.Request
	p   reader
	all books
}

// Reader reads what the viewer knows.
func (a *Web) Reader(r *http.Request) (Reader, error) {
	p, err := a.reader(r)
	return Reader{a, r, p, a.books(r)}, err
}

// Books returns the books that the viewer reads now and did not read to the end, the last one first.
func (x Reader) Books() (list []ref.Ref) {
	for _, b := range x.p.open() {
		if !b.Next.IsZero() {
			list = append(list, b.Volume)
		}
	}
	return list
}

// Steps returns what to do with some things, in the same order. A book gives its next section, and a concept the section that defines it, or the concept when the viewer read that section. What is in no book is absent, and so is a book that the viewer read to the end.
func (x Reader) Steps(things []ref.Ref) ([]Step, error) {
	if len(things) == 0 {
		return nil, nil
	}
	found, err := x.a.s.Find(x.r.Context(), things, x.a.u.Lang(x.r))
	if err != nil {
		return nil, err
	}
	type spot struct {
		of    ref.Ref
		b     *book
		f     library.Found
		at    library.Place
		parts []Part // the numbered sections of the chapter
	}
	var spots []spot
	var parts []Part
	var sections []ref.Ref
	for _, of := range things {
		f, ok := found[of]
		if !ok || f.Gone != "" {
			continue
		}
		b, err := x.all.in(f.Ref.Subject())
		if err != nil {
			return nil, err
		}
		path := f.Section
		if f.Ref.Kind == ref.Volume {
			path = b.next(b.Volume(f.Name), x.p)
		}
		at, ok := b.Section(path)
		if !ok {
			continue
		}
		s := spot{of: of, b: b, f: f, at: at}
		sections = append(sections, b.ref(ref.Section, path))
		for _, c := range library.Steps(at.Chapter) {
			part := Part{b.ref(ref.Section, c.Path), b.concepts(c.Path)}
			s.parts, parts, sections = append(s.parts, part), append(parts, part), append(sections, part.Section)
		}
		spots = append(spots, s)
	}
	read, tiles := map[ref.Ref]bool{}, map[ref.Ref]int{}
	if x.a.opt.Finished != nil && len(sections) > 0 {
		if read, err = x.a.opt.Finished(x.r, sections...); err != nil {
			return nil, err
		}
	}
	if x.a.opt.Tiles != nil && len(parts) > 0 {
		if tiles, err = x.a.opt.Tiles(x.r, parts...); err != nil {
			return nil, err
		}
	}
	out := make([]Step, len(spots))
	for i, t := range spots {
		s, err := x.step(t.b, t.f, t.at, read[t.b.ref(ref.Section, t.at.Section.Path)])
		if err != nil {
			return nil, err
		}
		s.Of, s.All = t.of, len(t.parts)
		for _, c := range t.parts {
			state := byte('0' + tiles[c.Section]) //nolint:gosec // a tile is at most 3
			if read[c.Section] {
				s.Read++
			} else if c.Section == s.Section {
				state = 'n'
			}
			s.Tiles += string(state)
		}
		if x.a.opt.Tiles == nil {
			s.Tiles = ""
		}
		out[i] = s
	}
	return out, nil
}

// step returns the step for a thing that was found in a section.
func (x Reader) step(b *book, f library.Found, at library.Place, read bool) (Step, error) {
	link, book := b.section(at.Section, ""), b.link(at.Volume, x.p)
	s := Step{Kind: ref.Section, URL: link.URL, Number: link.Number, Name: link.Name, Section: link.Ref(), Done: read, BookURL: book.URL, Cover: book.Cover, Chapter: at.Chapter.Number}
	if s.Cover.Part = 0; at.Section.Kind == "opening" {
		s.Name = b.name(at.Chapter.Title)
	}
	if f.Ref.Kind == ref.Exercise || f.Ref.Kind == ref.Concept && read {
		title := f.Heading()
		s.Kind, s.URL, s.Number, s.Minutes = f.Ref.Kind, f.URL, "", anExercise
		s.Name = Name{template.HTML(template.HTMLEscapeString(title)), title} //nolint:gosec // it is escaped
		return s, nil
	}
	minutes, err := x.a.s.Minutes(x.r.Context(), b.Edition, at.Volume.Code)
	s.Minutes = minutes[at.Section.Path]
	for _, c := range b.concepts(at.Section.Path) {
		if !x.p.Knows[c] {
			s.New++
		}
	}
	return s, err
}

// next returns the path of the section to go on with in a book. It is empty when the person read all. A book that they did not begin starts with the first page of its first chapter.
func (b *book) next(v *pack.Volume, p reader) string {
	if v == nil {
		return ""
	}
	if read := p.begun[b.ref(ref.Volume, v.Code)]; !read.Volume.IsZero() {
		_, path, _ := strings.Cut(read.Next.Key, "/")
		return path
	}
	at := b.first(v, p)
	if at < 0 {
		return ""
	}
	c := &v.Chapters[at]
	if i := slices.IndexFunc(c.Sections, func(s pack.Section) bool { return s.Kind == "opening" }); i >= 0 {
		return c.Sections[i].Path
	}
	return library.Steps(c)[0].Path
}

// first returns the place of the chapter where a person begins a book: the first one with numbers, without the ones whose concepts they know already. A person who knows all begins at the front. It is -1 when no chapter has numbers.
func (b *book) first(v *pack.Volume, p reader) int {
	front := -1
	for i := range v.Chapters {
		c := &v.Chapters[i]
		if len(library.Steps(c)) == 0 {
			continue
		}
		if front < 0 {
			front = i
		}
		list := b.defines(c)
		if len(list) == 0 || slices.ContainsFunc(list, func(id string) bool { return !p.Knows[b.ref(ref.Concept, id)] }) {
			return i
		}
	}
	return front
}

// mostExercises is how many exercises of one book Exercises and About look at.
const mostExercises = 60

// Exercises returns exercises for some sections that the viewer read and did not solve yet. The ones that train a concept of the sections are first, then the questions in the sections, and then the exercises of the chapters that the viewer read to the end.
func (x Reader) Exercises(sections []ref.Ref) (list []ref.Ref, err error) {
	found, err := x.a.s.Find(x.r.Context(), sections, "")
	if err != nil {
		return nil, err
	}
	type work struct {
		b        *book
		names    []string // of the concepts
		sections []string
	}
	var all []*work // one for each subject
	for _, s := range sections {
		f, ok := found[s]
		if !ok || f.Gone != "" {
			continue
		}
		b, err := x.all.in(f.Ref.Subject())
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(all, func(w *work) bool { return w.b == b })
		if i < 0 {
			i, all = len(all), append(all, &work{b: b})
		}
		w := all[i]
		w.names, w.sections = append(w.names, b.Defines(f.Section)...), append(w.sections, f.Section)
		if p, ok := b.Section(f.Section); ok && x.finished(b, p.Chapter) {
			for _, c := range p.Chapter.Sections {
				if c.Kind == "exercises" {
					w.sections = append(w.sections, c.Path)
				}
			}
		}
	}
	for _, w := range all {
		labels, err := x.a.s.Trains(x.r.Context(), w.b.Edition, mostExercises, w.names...)
		if err != nil {
			return nil, err
		}
		more, err := x.a.s.Exercises(x.r.Context(), w.b.Edition, mostExercises, w.sections...)
		if err != nil {
			return nil, err
		}
		some, err := x.a.unsolved(x.r, w.b, append(labels, more...))
		if err != nil {
			return nil, err
		}
		list = append(list, some...)
	}
	return list, nil
}

// finished says whether the viewer read all numbered sections of a chapter.
func (x Reader) finished(b *book, c *pack.Chapter) bool {
	for _, s := range library.Steps(c) {
		if !slices.Contains(x.p.Read, b.ref(ref.Section, s.Path)) {
			return false
		}
	}
	return true
}

// About returns exercises for some concepts that the viewer did not solve, in the order of the book.
func (x Reader) About(concepts []ref.Ref) (list []ref.Ref, err error) {
	bySubject := map[string][]ref.Ref{}
	var subjects []string
	for _, c := range concepts {
		subject := c.Subject()
		if bySubject[subject] == nil {
			subjects = append(subjects, subject)
		}
		bySubject[subject] = append(bySubject[subject], c)
	}
	for _, subject := range subjects {
		b, err := x.all.in(subject)
		if err != nil {
			return nil, err
		}
		some, err := x.a.untried(x.r, b, bySubject[subject], mostExercises)
		if err != nil {
			return nil, err
		}
		list = append(list, some...)
	}
	return list, nil
}

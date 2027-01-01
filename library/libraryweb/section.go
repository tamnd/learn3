package libraryweb

import (
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// This file has the page of a section.

// chapter has its first page as its own link, so the list does not have the title of the chapter two times.
type chapter struct {
	Link
	Links []Link
}

// finished marks the sections of a chapter that the viewer read.
func (a *Web) finished(r *http.Request, c *chapter) error {
	if a.opt.Finished == nil {
		return nil
	}
	links := map[ref.Ref]*Link{}
	if c.URL != "" {
		links[c.Ref()] = &c.Link
	}
	for i := range c.Links {
		links[c.Links[i].Ref()] = &c.Links[i]
	}
	read, err := a.opt.Finished(r, slices.Collect(maps.Keys(links))...)
	for x, l := range links {
		l.Done = read[x]
	}
	return err
}

// ref returns the section of a link.
// Ref returns the section of a link to a section.
func (l Link) Ref() ref.Ref { return ref.Ref{Kind: ref.Section, Key: strings.TrimPrefix(l.URL, "/")} }

func (b *book) chapter(c *pack.Chapter, here string) chapter {
	out := chapter{Link: Link{Number: c.Number, Name: b.name(c.Title)}}
	for i := range c.Sections {
		s := &c.Sections[i]
		if s.Kind == "opening" {
			out.URL, out.Here = b.url(s.Path), s.Path == here
			continue
		}
		out.Links = append(out.Links, b.section(s, here))
	}
	return out
}

type sectionData struct {
	me      ref.Ref
	Volume  Link
	Chapter chapter
	Minutes int
	Number  string
	Name    Name

	Text  template.HTML
	In    string        // the language of the text
	Other []string      // the other languages that this text has
	Draft bool          // nobody has read this translation
	Want  template.HTML // the button to put it on the list
	Prev  *Link
	Next  *Link

	Top       template.HTML // what the viewer wrote about it
	Finish    template.HTML
	Try       string // the address of an exercise for the concepts of the section
	Notes     template.HTML
	Questions template.HTML
	Errors    template.HTML

	Rights Rights
}

// Shows returns the section for the preview of a link to the page.
func (d sectionData) Shows() ref.Ref { return d.me }

func (a *Web) section(w http.ResponseWriter, r *http.Request, b *book, p library.Place) error {
	text, in, err := a.s.Section(r.Context(), b.Edition, p.Section.Path, b.lang)
	if err != nil {
		return err
	}
	items, err := a.s.Items(r.Context(), b.Edition, p.Section.Path)
	if err != nil {
		return err
	}
	marks, err := a.marks(r, b, items)
	if err != nil {
		return err
	}
	page := ref.Ref{Kind: ref.Section, Key: b.Info.Subject + "/" + p.Section.Path}
	text = library.Marks(text, func(label string) string { return marks[label] })
	if p.Section.Kind == "exercises" {
		if text, err = a.prompts(r, page, text); err != nil {
			return err
		}
	}
	d := sectionData{
		me:     page,
		Volume: b.volume(p.Volume), Chapter: b.chapter(p.Chapter, p.Section.Path),
		Number: p.Section.Number, Name: b.name(p.Section.Title),
		Text: template.HTML(text), //nolint:gosec // library makes this HTML from the tokens that a pack can have
		In:   in, Draft: p.Section.State[in] == "draft", Rights: b.rights(),
	}
	if p.Section.Kind == "opening" {
		d.Number = p.Chapter.Number
	}
	for i, lang := range b.Info.Languages {
		if lang != in && (i == 0 || p.Section.State[lang] != "") {
			d.Other = append(d.Other, lang)
		}
	}
	prev, next := b.Around(p)
	for _, x := range []struct {
		to   library.Place
		link **Link
	}{{prev, &d.Prev}, {next, &d.Next}} {
		if x.to.Section != nil {
			l := b.section(x.to.Section, "")
			*x.link = &l
		}
	}
	if err := a.finished(r, &d.Chapter); err != nil {
		return err
	}
	done := d.Chapter.Here && d.Chapter.Done || slices.ContainsFunc(d.Chapter.Links, func(l Link) bool { return l.Here && l.Done })
	if d.Want, err = a.want(r, page, done); err != nil {
		return err
	}
	if err := a.end(r, b, p, &d); err != nil {
		return err
	}
	var shown []ref.Ref
	for _, label := range append([]string{p.Section.Label}, labels(items)...) {
		if to, ok := doc.Label(label, b.Info.Subject); ok {
			shown = append(shown, to)
		}
	}
	if d.Notes, err = a.notes(r, page, shown...); err != nil {
		return err
	}
	if d.Questions, err = a.questions(r, page); err != nil {
		return err
	}
	if d.Errors, err = a.errors(r, page, in); err != nil {
		return err
	}
	return a.web.Show(w, r, "section", d)
}

// mostTries is how many exercises for the concepts of a section the page looks at to find one that the viewer did not solve.
const mostTries = 12

// end adds what the page knows about the way of the viewer: the tiles of the chapter, the time, the end of the section and the next exercise.
func (a *Web) end(r *http.Request, b *book, p library.Place, d *sectionData) error {
	minutes, err := a.s.Minutes(r.Context(), b.Edition, p.Volume.Code)
	if err != nil {
		return err
	}
	d.Minutes = minutes[p.Section.Path]
	e := End{Part: Part{b.ref(ref.Section, p.Section.Path), b.concepts(p.Section.Path)}, Chapter: p.Chapter.Number, Minutes: d.Minutes}
	for _, s := range library.Steps(p.Chapter) {
		e.Steps = append(e.Steps, Part{b.ref(ref.Section, s.Path), b.concepts(s.Path)})
		if s == p.Section {
			e.Number = s.Number
		}
	}
	if a.opt.Tiles != nil {
		tiles, err := a.opt.Tiles(r, e.Steps...)
		if err != nil {
			return err
		}
		for _, s := range e.Steps {
			e.Tiles += string(byte('0' + tiles[s.Section])) //nolint:gosec // a tile is at most 3
			if i := slices.IndexFunc(d.Chapter.Links, func(l Link) bool { return l.Ref() == s.Section }); i >= 0 {
				l := &d.Chapter.Links[i]
				l.Tile, l.Step = tiles[s.Section], true
				if l.Done {
					e.Read++
				}
			}
		}
	}
	if a.opt.Finish != nil {
		if d.Top, d.Finish, err = a.opt.Finish(r, e); err != nil {
			return err
		}
	}
	d.Try, err = a.try(r, b, e.Concepts)
	return err
}

// try finds the first exercise for some concepts that the viewer did not solve.
func (a *Web) try(r *http.Request, b *book, concepts []ref.Ref) (string, error) {
	list, err := a.untried(r, b, concepts, mostTries)
	if err != nil || len(list) == 0 {
		return "", err
	}
	return Item(list[0]), nil
}

// untried looks at the first exercises for some concepts of one book, at most limit of them, and returns the ones that the viewer did not solve.
func (a *Web) untried(r *http.Request, b *book, concepts []ref.Ref, limit int) ([]ref.Ref, error) {
	names := make([]string, len(concepts))
	for i, c := range concepts {
		_, names[i], _ = strings.Cut(c.Key, "/")
	}
	labels, err := a.s.Trains(r.Context(), b.Edition, limit, names...)
	if err != nil {
		return nil, err
	}
	return a.unsolved(r, b, labels)
}

// unsolved returns the exercises with some labels that the viewer did not solve.
func (a *Web) unsolved(r *http.Request, b *book, labels []string) ([]ref.Ref, error) {
	if a.opt.Untried == nil {
		return nil, nil
	}
	var list []ref.Ref
	for _, label := range labels {
		if x, ok := doc.Label(label, b.Info.Subject); ok && x.Kind == ref.Exercise && !slices.Contains(list, x) {
			list = append(list, x)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	free, err := a.opt.Untried(r, list...)
	return slices.DeleteFunc(list, func(x ref.Ref) bool { return !free[x] }), err
}

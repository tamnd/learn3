package full

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// todaySections is the largest number of sections that the form for a post offers.
const todaySections = 4

// mostExercises is a limit for the exercises of one book in the numbers of a post.
const mostExercises = 5000

// reached joins the books with what a person did in them, for the posts.
type reached struct {
	content   *library.Service
	known     *progress.Service
	exercises *practice.Service // nil when the site does not have it
	notes     *note.Service     // the same
	cards     ref.Lookup
}

// extent is a chapter or a book.
type extent struct {
	edition *library.Edition
	steps   []progress.Section // the numbered sections
	pages   []string           // the names of all pages
}

// extent returns the chapter of a section, or a book.
func (x reached) extent(ctx context.Context, thing ref.Ref) (out extent, err error) {
	none := errs.New(errs.NotFound, "this page does not exist")
	if thing.Kind != ref.Section && thing.Kind != ref.Volume {
		return out, none
	}
	f, e, err := present(ctx, x.content, thing, none)
	if err != nil {
		return out, err
	}
	out.edition = e
	var chapters []*pack.Chapter
	if thing.Kind == ref.Volume {
		book := e.Volume(f.Name)
		for i := range book.Chapters {
			chapters = append(chapters, &book.Chapters[i])
		}
	} else if p, ok := e.Section(f.Name); ok {
		chapters = append(chapters, p.Chapter)
	}
	for _, c := range chapters {
		for i := range c.Sections {
			out.pages = append(out.pages, c.Sections[i].Path)
		}
		for _, s := range library.Steps(c) {
			one := progress.Section{Ref: of(ref.Section, e.Info.Subject, s.Path)}
			for _, name := range e.Defines(s.Path) {
				one.Concepts = append(one.Concepts, of(ref.Concept, e.Info.Subject, name))
			}
			out.steps = append(out.steps, one)
		}
	}
	return out, nil
}

// tiles says how far a person is with the sections of a chapter or a book.
func (x reached) tiles(ctx context.Context, v access.Viewer, steps []progress.Section) (string, error) {
	found, err := x.known.Tiles(ctx, v, steps...)
	var out strings.Builder
	for _, s := range steps {
		out.WriteByte(byte('0' + found[s.Ref]))
	}
	return out.String(), err
}

// finished gives the numbers of a chapter or a book that a person read to its end, and the day of the last section. The numbers are nil when they did not. A section stands for its chapter.
func (x reached) finished(ctx context.Context, v access.Viewer, thing ref.Ref) (out *post.Facts, last time.Time, err error) {
	in, err := x.extent(ctx, thing)
	if err != nil {
		return nil, last, err
	}
	steps := in.steps
	var sections, concepts []ref.Ref
	for _, s := range steps {
		sections, concepts = append(sections, s.Ref), append(concepts, s.Concepts...)
	}
	read, err := x.known.WhenRead(ctx, v, sections...)
	if err != nil || len(steps) == 0 || len(read) < len(steps) {
		return nil, last, err
	}
	out = &post.Facts{Sections: len(steps), Concepts: len(concepts)}
	if out.Tiles, err = x.tiles(ctx, v, steps); err != nil {
		return nil, last, err
	}
	var first time.Time
	for _, s := range steps {
		at := read[s.Ref]
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(last) {
			last = at
		}
	}
	zone := v.Location()
	out.Days = 1 + int(day.Of(last.In(zone))-day.Of(first.In(zone)))
	if x.exercises == nil {
		return out, last, nil
	}
	labels, err := x.content.Exercises(ctx, in.edition, mostExercises, in.pages...)
	if err != nil {
		return nil, last, err
	}
	all := make([]ref.Ref, len(labels))
	for i, l := range labels {
		all[i] = of(ref.Exercise, in.edition.Info.Subject, l)
	}
	states, err := x.exercises.States(ctx, v, all...)
	out.Exercises = len(states)
	return out, last, err
}

// opening returns the first page of the chapter of a section. It stands for the chapter.
func opening(ctx context.Context, content *library.Service, section ref.Ref) (ref.Ref, error) {
	f, e, err := present(ctx, content, section, noSection)
	if err != nil {
		return ref.Ref{}, err
	}
	p, ok := e.Section(f.Name)
	if !ok || len(p.Chapter.Sections) == 0 {
		return section, nil
	}
	return of(ref.Section, e.Info.Subject, p.Chapter.Sections[0].Path), nil
}

// today returns the sections that a person read today, the last one first, with what they understood.
func (x reached) today(ctx context.Context, v access.Viewer) (list []postweb.Read, err error) {
	if !v.SignedIn() {
		return nil, nil
	}
	done, err := x.known.Sections(ctx, v)
	if err != nil {
		return nil, err
	}
	begin := day.Of(time.Now().In(v.Location())).Start(v.Location())
	var sections []ref.Ref
	for _, d := range done {
		if d.At.Before(begin) || len(sections) == todaySections {
			break
		}
		sections = append(sections, d.Section)
	}
	if len(sections) == 0 {
		return nil, nil
	}
	cards, err := x.cards(ctx, sections)
	if err != nil {
		return nil, err
	}
	sections = slices.DeleteFunc(sections, func(s ref.Ref) bool { return cards[s].URL == "" })
	for _, s := range sections {
		one := postweb.Read{Card: cards[s]}
		if f, e, err := present(ctx, x.content, s, noSection); err == nil {
			if p, ok := e.Section(f.Name); ok {
				one.Number = p.Section.Number
			}
		}
		list = append(list, one)
	}
	if x.notes == nil {
		return list, nil
	}
	wrote, err := x.notes.Understood(ctx, v, sections...)
	for _, n := range wrote {
		if i := slices.Index(sections, n.Place.Ref); i >= 0 {
			list[i].Text = n.Text
		}
	}
	return list, err
}

// spots gives the places of things in the books, with how the viewer stands with each of them.
func (x reached) spots(web func() *libraryweb.Web) func(r *http.Request, things []ref.Ref) (map[ref.Ref]postweb.Spot, error) {
	return func(r *http.Request, things []ref.Ref) (map[ref.Ref]postweb.Spot, error) {
		found, err := web().Spots(r, things)
		if err != nil {
			return nil, err
		}
		out := make(map[ref.Ref]postweb.Spot, len(found))
		for thing, s := range found {
			at := postweb.Spot{Cover: s.Cover, Book: s.Plain, Number: s.Chapter, Chapter: s.In}
			if thing.Kind == ref.Section {
				at.Section = s.Number
			}
			out[thing] = at
		}
		v := access.From(r.Context())
		if x.known == nil || !v.SignedIn() || len(found) == 0 {
			return out, nil
		}
		done, err := x.known.Sections(r.Context(), v)
		if err != nil {
			return nil, err
		}
		sections := make([]ref.Ref, len(done))
		for i, d := range done {
			sections[i] = d.Section
		}
		read, err := x.known.WhenRead(r.Context(), v, slices.Collect(maps.Keys(found))...)
		if err != nil {
			return nil, err
		}
		books, err := x.content.Reading(r.Context(), sections)
		if err != nil {
			return nil, err
		}
		begun := map[ref.Ref]bool{}
		for _, b := range books {
			begun[b.Volume] = true
		}
		for thing, s := range out {
			_, s.Read = read[thing]
			s.Ahead = thing.Kind == ref.Section && !s.Read && begun[found[thing].Book]
			out[thing] = s
		}
		return out, nil
	}
}

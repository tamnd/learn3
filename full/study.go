package full

import (
	"context"
	"html/template"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteweb"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/progress/progressweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/review/reviewweb"
)

// The functions here give the content of the library to the features for the study of a person.

// present finds one thing with its current name, and the edition that it is in.
func present(ctx context.Context, content *library.Service, x ref.Ref, none error) (library.Found, *library.Edition, error) {
	found, err := content.Find(ctx, []ref.Ref{x}, "")
	if err != nil {
		return library.Found{}, nil, err
	}
	f, ok := found[x]
	if !ok || f.Gone != "" {
		return library.Found{}, nil, none
	}
	e, err := content.Current(ctx, f.Ref.Subject())
	return f, e, err
}

var (
	noExercise = errs.New(errs.NotFound, "there is no such exercise")
	noSection  = errs.New(errs.NotFound, "there is no such section")
)

// exercise finds an exercise for the practice.
func exercise(content *library.Service) func(ctx context.Context, x ref.Ref) (practice.Exercise, error) {
	return func(ctx context.Context, x ref.Ref) (practice.Exercise, error) {
		if x.Kind != ref.Exercise {
			return practice.Exercise{}, noExercise
		}
		f, e, err := present(ctx, content, x, noExercise)
		if err != nil {
			return practice.Exercise{}, err
		}
		i, err := content.Item(ctx, e, f.Name)
		if err != nil {
			return practice.Exercise{}, err
		}
		return practice.Exercise{Ref: f.Ref, Hint: slices.Contains(i.Answers, pack.Hint), Solution: slices.ContainsFunc(i.Answers, func(kind string) bool { return kind != pack.Hint })}, nil
	}
}

// ties finds the concepts that an exercise is about for the progress. A person who can say a theorem knows a little of its concepts, and no more.
func ties(content *library.Service) func(ctx context.Context, x ref.Ref) ([]progress.Tie, error) {
	return func(ctx context.Context, x ref.Ref) ([]progress.Tie, error) {
		f, e, err := present(ctx, content, x, noExercise)
		if err != nil {
			return nil, err
		}
		list, err := content.Ties(ctx, e, f.Name)
		out := make([]progress.Tie, len(list))
		for i, t := range list {
			out[i] = progress.Tie{Concept: ref.Ref{Kind: ref.Concept, Key: e.Info.Subject + "/" + t.Concept}, Weight: progress.Near}
			if t.Direct && f.Ref.Kind == ref.Exercise {
				out[i].Weight = progress.Direct
			}
		}
		return out, err
	}
}

// section finds a section and what it defines for the progress.
func section(content *library.Service) func(ctx context.Context, x ref.Ref) (progress.Section, error) {
	return func(ctx context.Context, x ref.Ref) (progress.Section, error) {
		if x.Kind != ref.Section {
			return progress.Section{}, noSection
		}
		f, e, err := present(ctx, content, x, noSection)
		if err != nil {
			return progress.Section{}, err
		}
		p, ok := e.Section(f.Name)
		if !ok {
			return progress.Section{}, noSection
		}
		out := progress.Section{Ref: ref.Ref{Kind: ref.Section, Key: e.Info.Subject + "/" + p.Section.Path}}
		for _, id := range e.Defines(p.Section.Path) {
			out.Concepts = append(out.Concepts, ref.Ref{Kind: ref.Concept, Key: e.Info.Subject + "/" + id})
		}
		return out, nil
	}
}

// current gives the current names of all things in the books.
func current(content *library.Service) func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	return func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
		found, err := content.Find(ctx, refs, "")
		out := make(map[ref.Ref]ref.Ref, len(found))
		for x, f := range found {
			if f.Gone == "" {
				out[x] = f.Ref
			}
		}
		return out, err
	}
}

// concepts gives the current names of concepts for the progress.
func concepts(content *library.Service) func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	return func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
		found, err := content.Find(ctx, refs, "")
		out := make(map[ref.Ref]ref.Ref, len(found))
		for x, f := range found {
			if f.Gone == "" && f.Ref.Kind == ref.Concept {
				out[x] = f.Ref
			}
		}
		return out, err
	}
}

// volumes gives the books that a person reads for the page of the progress.
func volumes(content *library.Service) func(ctx context.Context, sections []ref.Ref) ([]progressweb.Volume, error) {
	return func(ctx context.Context, sections []ref.Ref) ([]progressweb.Volume, error) {
		list, err := content.Reading(ctx, sections)
		out := make([]progressweb.Volume, len(list))
		for i, x := range list {
			out[i] = progressweb.Volume{Ref: x.Volume, Read: x.Read, All: x.All}
		}
		return out, err
	}
}

// faces makes cards from things in the books.
func faces(content *library.Service) func(ctx context.Context, lang string, sources ...ref.Ref) (map[ref.Ref]review.Face, error) {
	return func(ctx context.Context, lang string, sources ...ref.Ref) (map[ref.Ref]review.Face, error) {
		list, err := content.Faces(ctx, lang, sources...)
		out := make(map[ref.Ref]review.Face, len(list))
		for x, f := range list {
			out[x] = review.Face{Source: f.Ref, Title: f.Title, Place: f.Place, URL: f.URL, Front: f.Front, Back: f.Back, Lang: f.Lang}
		}
		return out, err
	}
}

// sides gives the cards in a note.
func sides(notes *note.Service) func(ctx context.Context, person, x id.ID) ([]review.Sides, error) {
	return func(ctx context.Context, person, x id.ID) ([]review.Sides, error) {
		list, err := notes.Cards(ctx, person, x)
		out := make([]review.Sides, len(list))
		for i, b := range list {
			out[i].Front, out[i].Back = b.Sides()
		}
		return out, err
	}
}

// asks finds what a section can make cards from.
func asks(content *library.Service) func(r *http.Request, section ref.Ref) ([]ref.Ref, error) {
	return func(r *http.Request, section ref.Ref) ([]ref.Ref, error) {
		f, e, err := present(r.Context(), content, section, noSection)
		if errs.KindOf(err) == errs.NotFound {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		p, ok := e.Section(f.Name)
		if !ok {
			return nil, nil
		}
		return content.Questions(r.Context(), e, p.Section.Path)
	}
}

// ends has the features that take part at the end of a section. Each one can be nil, but not the first.
type ends struct {
	known *progressweb.Web
	notes *noteweb.Web
	cards *reviewweb.Web

	// tell returns the address where a person tells that they finished a chapter, from its first page. books is there with it.
	tell  func(first ref.Ref) string
	books *library.Service

	// friend returns the address where a person reads the next chapter with a friend, or nothing. It is nil on a site without it.
	friend func(r *http.Request, section ref.Ref) (string, error)
}

// finish joins the end of a section: the person says that they read it, writes what they understood, says which concepts they can explain, and can make cards.
func (x ends) finish(r *http.Request, e libraryweb.End) (top, html template.HTML, err error) {
	at := progressweb.Ended{Section: e.Section, Number: e.Number, Chapter: e.Chapter, Read: e.Read, All: len(e.Steps), Tiles: e.Tiles, Minutes: e.Minutes}
	var chapter []ref.Ref
	for _, s := range e.Steps {
		at.New += len(s.Concepts)
	}
	if at.Whole() {
		for _, s := range e.Steps {
			chapter = append(chapter, s.Section)
		}
		if x.tell != nil {
			first, err := opening(r.Context(), x.books, e.Section)
			if err != nil {
				return "", "", err
			}
			at.Tell = x.tell(first)
		}
		if x.friend != nil && access.From(r.Context()).SignedIn() {
			if at.Friend, err = x.friend(r, e.Section); err != nil {
				return "", "", err
			}
		}
	}
	html, read, err := x.known.Finish(r, at)
	if err != nil {
		return "", "", err
	}
	var wrote template.HTML
	if x.notes != nil {
		if top, wrote, err = x.notes.Understood(r, e.Section, chapter); err != nil {
			return "", "", err
		}
	}
	if !read {
		return top, html, nil
	}
	ask, err := x.known.Explain(r, e.Concepts)
	if err != nil {
		return "", "", err
	}
	html += wrote + ask
	if x.cards != nil {
		more, err := x.cards.Offer(r, e.Section)
		return top, html + more, err
	}
	return top, html, nil
}

// untried says which exercises a person did not solve.
func untried(exercises *practice.Service) func(r *http.Request, list ...ref.Ref) (map[ref.Ref]bool, error) {
	return func(r *http.Request, list ...ref.Ref) (map[ref.Ref]bool, error) {
		v := access.From(r.Context())
		if !v.SignedIn() {
			return nil, nil
		}
		states, err := exercises.States(r.Context(), v, list...)
		out := make(map[ref.Ref]bool, len(list))
		for _, x := range list {
			out[x] = states[x] != practice.Solved
		}
		return out, err
	}
}

// tiles says how far a person is with the sections of a book.
func tiles(known *progress.Service) func(r *http.Request, sections ...libraryweb.Part) (map[ref.Ref]int, error) {
	return func(r *http.Request, sections ...libraryweb.Part) (map[ref.Ref]int, error) {
		list := make([]progress.Section, len(sections))
		for i, x := range sections {
			list[i] = progress.Section{Ref: x.Section, Concepts: x.Concepts}
		}
		found, err := known.Tiles(r.Context(), access.From(r.Context()), list...)
		out := make(map[ref.Ref]int, len(found))
		for x, t := range found {
			out[x] = int(t)
		}
		return out, err
	}
}

// learner says what a person read and met, so that the pages of the books show the ones that they can read.
func learner(known *progress.Service) func(r *http.Request) (libraryweb.Learner, error) {
	return func(r *http.Request) (l libraryweb.Learner, err error) {
		v := access.From(r.Context())
		if !v.SignedIn() {
			return l, nil
		}
		read, err := known.Sections(r.Context(), v)
		if err != nil {
			return l, err
		}
		for _, x := range read {
			l.Read = append(l.Read, x.Section)
		}
		all, err := known.All(r.Context(), v)
		l.Knows = make(map[ref.Ref]bool, len(all))
		for _, c := range all {
			l.Knows[c.Ref] = c.State >= progress.Met
		}
		return l, err
	}
}

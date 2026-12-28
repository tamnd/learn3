package full

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/path/pathweb"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// ways joins the books with what a person learned, for the paths to a goal.
type ways struct {
	content   *library.Service
	known     *progress.Service // nil when the site does not have it
	exercises *practice.Service // the same
}

func of(kind ref.Kind, subject, key string) ref.Ref {
	return ref.Ref{Kind: kind, Key: subject + "/" + key}
}

// done says which steps of a path a person did.
func (y ways) done(ctx context.Context, v access.Viewer, steps []path.Step) (map[path.Task]bool, error) {
	out, things := map[path.Task]bool{}, map[ref.Kind][]ref.Ref{}
	for _, k := range steps {
		things[k.Ref.Kind] = append(things[k.Ref.Kind], k.Ref)
	}
	if y.known != nil && things[ref.Section] != nil {
		read, err := y.known.WhenRead(ctx, v, things[ref.Section]...)
		if err != nil {
			return nil, err
		}
		for x := range read {
			out[path.Task{Ref: x, Rule: path.Read}] = true
		}
	}
	if y.known != nil && things[ref.Volume] != nil {
		all, err := y.known.Sections(ctx, v)
		if err != nil {
			return nil, err
		}
		sections := make([]ref.Ref, len(all))
		for i, d := range all {
			sections[i] = d.Section
		}
		books, err := y.content.Reading(ctx, sections)
		if err != nil {
			return nil, err
		}
		for _, b := range books {
			out[path.Task{Ref: b.Volume, Rule: path.Read}] = b.Read == b.All
		}
	}
	if y.known != nil && things[ref.Concept] != nil {
		states, err := y.known.States(ctx, v, things[ref.Concept]...)
		if err != nil {
			return nil, err
		}
		for x, state := range states {
			out[path.Task{Ref: x, Rule: path.Practised}] = state >= progress.Practised
			out[path.Task{Ref: x, Rule: path.Known}] = state >= progress.Known
		}
	}
	if y.exercises != nil && things[ref.Exercise] != nil {
		states, err := y.exercises.States(ctx, v, things[ref.Exercise]...)
		if err != nil {
			return nil, err
		}
		for x, state := range states {
			out[path.Task{Ref: x, Rule: path.Practised}] = state == practice.Solved || state == practice.InPart
		}
	}
	return out, nil
}

// current gives the names that the things in a path have now. The library knows its old names, and the cards of the other features say what is still there.
func (y ways) current(cards ref.Lookup) func(ctx context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	names := current(y.content)
	return func(ctx context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
		out, err := names(ctx, things...)
		if err != nil {
			return nil, err
		}
		var others []ref.Ref
		for _, x := range things {
			if !slices.Contains(y.content.Kinds(), x.Kind) {
				others = append(others, x)
			}
		}
		if len(others) == 0 {
			return out, nil
		}
		found, err := cards(ctx, others)
		for x := range found {
			out[x] = x
		}
		return out, err
	}
}

// target is what some goals ask for.
type target struct {
	e        *library.Edition
	refs     []ref.Ref // the goals with the names that they have now
	concepts []string  // the ones to learn with all that they need
	inside   []string  // the concepts of books that a person wants to read without what comes before them
	sections []string  // the sections that are a goal
	books    []string  // the sections of the books that are a goal
}

// aim reads some goals. With before, a goal that is a book also asks for all that its reader has to know first.
func (y ways) aim(ctx context.Context, before bool, goals []ref.Ref) (t target, err error) {
	for _, g := range goals {
		none := errs.Field("goals", "there is nothing with the name %s", g)
		f, e, err := present(ctx, y.content, g, none)
		if err != nil {
			return t, err
		}
		if t.e == nil {
			t.e = e
		}
		if t.e.Info.Subject != e.Info.Subject {
			return t, errs.Field("goals", "all goals of a path are from one subject")
		}
		t.refs = append(t.refs, f.Ref)
		switch g.Kind {
		case ref.Concept:
			t.concepts = append(t.concepts, f.Name)
		case ref.Section:
			p, ok := e.Section(f.Name)
			if !ok {
				return t, none
			}
			t.concepts, t.sections = append(t.concepts, e.Defines(p.Section.Path)...), append(t.sections, p.Section.Path)
		case ref.Volume:
			for _, s := range library.Sections(e.Volume(f.Name)) {
				t.books = append(t.books, s.Path)
				if before {
					t.concepts = append(t.concepts, e.Defines(s.Path)...)
				} else {
					t.inside = append(t.inside, e.Defines(s.Path)...)
				}
			}
		default:
			return t, errs.Field("goals", "a goal is a concept, a section or a book")
		}
	}
	return t, nil
}

// all returns the concepts of the goals and everything that they need.
func (t target) all() []string {
	list := append(t.e.Graph.AllNeeds(t.concepts...), t.concepts...)
	list = append(list, t.inside...)
	t.e.Graph.Sort(list)
	return slices.Compact(list)
}

// knows says what a person knows well enough to leave it out of a path.
func (y ways) knows(ctx context.Context, v access.Viewer, subject string) (func(concept string) bool, error) {
	known := map[string]bool{}
	if y.known != nil && v.SignedIn() {
		all, err := y.known.All(ctx, v)
		if err != nil {
			return nil, err
		}
		for _, c := range all {
			if c.State >= progress.Practised && c.Ref.Subject() == subject {
				known[c.Ref.Key[len(subject)+1:]] = true
			}
		}
	}
	return func(concept string) bool { return known[concept] }, nil
}

// way finds the steps from what a person knows to some goals.
func (y ways) way(ctx context.Context, v access.Viewer, before bool, goals ...ref.Ref) (path.Way, error) {
	t, err := y.aim(ctx, before, goals)
	if err != nil {
		return path.Way{}, err
	}
	e, subject := t.e, t.e.Info.Subject
	knows, err := y.knows(ctx, v, subject)
	if err != nil {
		return path.Way{}, err
	}
	learn := e.Graph.Way(knows, t.concepts...)
	sections, alone := e.Way(learn)
	for _, s := range t.sections {
		if !slices.Contains(sections, s) && !slices.Contains(t.books, s) {
			sections = append(sections, s)
		}
	}
	// A person reads a book in its own order, after what comes from other books.
	sections = append(slices.DeleteFunc(sections, func(s string) bool { return slices.Contains(t.books, s) }), t.books...)

	out := path.Way{Goals: t.refs}
	books := map[*pack.Volume]bool{}
	seen := map[string]bool{}
	for _, s := range sections {
		if p, ok := e.Section(s); ok && !seen[s] {
			seen[s], books[p.Volume] = true, true
			out.Steps = append(out.Steps, path.Step{Ref: of(ref.Section, subject, s)})
		}
	}
	for _, c := range alone {
		out.Steps = append(out.Steps, path.Step{Ref: of(ref.Concept, subject, c)})
	}
	out.Books = len(books)

	open := map[string]bool{}
	for _, c := range append(learn, t.inside...) {
		if !knows(c) {
			open[c] = true
		}
	}
	out.Concepts = len(t.all())
	out.Known = out.Concepts - len(open)
	return out, nil
}

// ask finds the next question of the check before a path. No has the concepts that the person does not know.
func (y ways) ask(ctx context.Context, v access.Viewer, goals, no []ref.Ref) (pathweb.Question, error) {
	var q pathweb.Question
	t, err := y.aim(ctx, true, goals)
	if err != nil {
		return q, err
	}
	subject := t.e.Info.Subject
	knows, err := y.knows(ctx, v, subject)
	if err != nil {
		return q, err
	}
	concept, open := t.e.Ask(t.all(), knows, func(c string) bool { return slices.Contains(no, of(ref.Concept, subject, c)) })
	if concept == "" {
		return q, nil
	}
	q.Concept, q.Open = of(ref.Concept, subject, concept), open
	train, _, err := y.content.Uses(ctx, t.e, concept, 1)
	if len(train) > 0 {
		q.Exercise = of(ref.Exercise, subject, train[0])
	}
	return q, err
}

// say stores an answer of the check.
func (y ways) say(ctx context.Context, v access.Viewer, concept ref.Ref, can bool) error {
	answer := progress.Seen
	if can {
		answer = progress.Can
	}
	return y.known.Say(ctx, v, concept, answer)
}

// places finds the books and the numbers of sections.
func (y ways) places(ctx context.Context, things []ref.Ref) (map[ref.Ref]pathweb.Place, error) {
	v := access.From(ctx)
	found, err := y.content.Find(ctx, things, v.Lang)
	if err != nil {
		return nil, err
	}
	out, books, editions := map[ref.Ref]pathweb.Place{}, map[ref.Ref]ref.Ref{}, map[string]*library.Edition{}
	var list []ref.Ref
	for x, f := range found {
		if f.Gone != "" || x.Kind != ref.Section {
			continue
		}
		e := editions[f.Ref.Subject()]
		if e == nil {
			if e, err = y.content.Current(ctx, f.Ref.Subject()); err != nil {
				return nil, err
			}
			editions[f.Ref.Subject()] = e
		}
		if p, ok := e.Section(f.Name); ok {
			out[x] = pathweb.Place{Number: p.Section.Number}
			books[x] = of(ref.Volume, e.Info.Subject, p.Volume.Code)
			list = append(list, books[x])
		}
	}
	cards, err := y.content.Resolve(ctx, v, list)
	for x, p := range out {
		p.Book = cards[books[x]]
		out[x] = p
	}
	return out, err
}

// search finds goals by a part of their names.
func (y ways) search(ctx context.Context, words string, most int) ([]ref.Card, error) {
	var refs []ref.Ref
	if x, ok := named(words, y.content.Subjects()); ok {
		refs = append(refs, x)
	}
	for _, subject := range y.content.Subjects() {
		e, err := y.content.Current(ctx, subject)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		refs = append(refs, e.Search(words, most)...)
	}
	cards, err := y.content.Resolve(ctx, access.From(ctx), refs)
	out := make([]ref.Card, 0, len(refs))
	for _, x := range refs {
		if c, ok := cards[x]; ok && len(out) < most && c.URL != "" {
			out = append(out, c)
		}
	}
	return out, err
}

// named reads an exact name: a reference, the label of an exercise, or the address of a page in a book.
func named(words string, subjects []string) (ref.Ref, bool) {
	words = strings.TrimSpace(words)
	if x, err := ref.Parse(words); err == nil && x.Subject() != "" {
		return x, true
	}
	u, err := url.Parse(words)
	if err != nil {
		return ref.Ref{}, false
	}
	first, rest, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")
	if !slices.Contains(subjects, first) || rest == "" {
		return doc.Label(words, subject)
	}
	kind, name, two := strings.Cut(rest, "/")
	switch {
	case kind == "item":
		return doc.Label(name, first)
	case kind == "concepts":
		return of(ref.Concept, first, name), name != ""
	case strings.HasPrefix(u.Fragment, "exr:"):
		return doc.Label(u.Fragment, first)
	case two:
		return of(ref.Section, first, rest), true
	}
	return of(ref.Volume, first, rest), true
}

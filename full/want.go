package full

import (
	"context"
	"html/template"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/want/wantweb"
)

// wantKinds has what a person can put on their list. For everything else they write their own words.
var wantKinds = []ref.Kind{ref.Volume, ref.Section, ref.Concept, ref.Exercise}

// wishes joins the list of what a person wants to learn with the books.
type wishes struct {
	content *library.Service
	known   *progress.Service // nil when the site does not have it
}

// ends finds what leaves the list after a person read a section or worked on an exercise. A book that they began is with the books that they read now, so it leaves too.
func (y wishes) ends(ctx context.Context, e event.Event) ([]ref.Ref, error) {
	list := append([]ref.Ref{}, e.About...)
	if e.Kind != "progress.read" {
		return list, nil
	}
	list = append(list, e.Object)
	f, now, err := present(ctx, y.content, e.Object, noSection)
	if errs.KindOf(err) == errs.NotFound {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	if p, ok := now.Section(f.Name); ok {
		list = append(list, of(ref.Volume, now.Info.Subject, p.Volume.Code))
	}
	return list, nil
}

// ready says how much the person in the context knows of what things need. A person who read about a concept knows it well enough to go on.
func (y wishes) ready(ctx context.Context, things []ref.Ref) (map[ref.Ref]wantweb.Ready, error) {
	v := access.From(ctx)
	all, err := y.known.All(ctx, v)
	if err != nil {
		return nil, err
	}
	met := make(map[ref.Ref]bool, len(all))
	for _, c := range all {
		met[c.Ref] = c.State >= progress.Met
	}
	found, err := y.content.Find(ctx, things, v.Lang)
	if err != nil {
		return nil, err
	}
	out, before, editions := map[ref.Ref]wantweb.Ready{}, map[ref.Ref]ref.Ref{}, map[string]*library.Edition{}
	var books []ref.Ref
	for x, f := range found {
		if f.Gone != "" {
			continue
		}
		subject := f.Ref.Subject()
		e := editions[subject]
		if e == nil {
			if e, err = y.content.Current(ctx, subject); err != nil {
				return nil, err
			}
			editions[subject] = e
		}
		needs, own := needed(e, f)
		var d wantweb.Ready
		missing := map[string]int{} // by book
		most := ""
		for _, id := range needs {
			d.All++
			if met[of(ref.Concept, subject, id)] {
				d.Known++
				continue
			}
			p, ok := e.Section(e.Concept(id).Home)
			if !ok || p.Volume.Code == own {
				continue
			}
			code := p.Volume.Code
			if missing[code]++; most == "" || missing[code] > missing[most] {
				most = code
			}
		}
		if d.All == 0 {
			continue
		}
		out[x] = d
		if most != "" {
			before[x] = of(ref.Volume, subject, most)
			books = append(books, before[x])
		}
	}
	cards, err := y.content.Resolve(ctx, v, books)
	for x, book := range before {
		d := out[x]
		d.After = ref.Card{Ref: book, Title: book.Key[len(book.Subject())+1:], URL: cards[book].URL}
		out[x] = d
	}
	return out, err
}

// needed returns the concepts that a person has to know before a thing, and the code of the book that the thing is in.
func needed(e *library.Edition, f library.Found) (needs []string, book string) {
	switch f.Ref.Kind {
	case ref.Volume:
		return e.Outside(f.Name), f.Name
	case ref.Concept:
		if p, ok := e.Section(e.Concept(f.Name).Home); ok {
			book = p.Volume.Code
		}
		needs = e.Graph.Needs(f.Name)
	case ref.Section:
		p, ok := e.Section(f.Name)
		if !ok {
			return nil, ""
		}
		book = p.Volume.Code
		here := e.Defines(p.Section.Path)
		for _, c := range here {
			for _, id := range e.Graph.Needs(c) {
				if !slices.Contains(here, id) && !slices.Contains(needs, id) {
					needs = append(needs, id)
				}
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(needs), func(id string) bool { return e.Concept(id) == nil }), book
}

// button gives the button of the list to the pages of the books. A page asks whether a person learned a book only when they practised half of its concepts.
func (y wishes) button(web *wantweb.Web) func(r *http.Request, thing ref.Ref, begun, end bool) (button, more template.HTML, err error) {
	return func(r *http.Request, thing ref.Ref, begun, end bool) (button, more template.HTML, err error) {
		if end && y.known != nil {
			if end, err = y.half(r.Context(), thing); err != nil {
				return "", "", err
			}
		}
		return web.Button(r, thing, begun, end)
	}
}

func (y wishes) half(ctx context.Context, book ref.Ref) (bool, error) {
	f, e, err := present(ctx, y.content, book, noSection)
	if err != nil {
		return false, err
	}
	var concepts []ref.Ref
	for _, s := range library.Sections(e.Volume(f.Name)) {
		for _, id := range e.Defines(s.Path) {
			concepts = append(concepts, of(ref.Concept, e.Info.Subject, id))
		}
	}
	states, err := y.known.States(ctx, access.From(ctx), concepts...)
	did := 0
	for _, state := range states {
		if state >= progress.Practised {
			did++
		}
	}
	return 2*did >= len(concepts), err
}

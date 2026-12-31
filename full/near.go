package full

import (
	"context"
	"html"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog/blogweb"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/post/postweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/ui"
)

// near finds the posts, the questions and the articles about what a person studies now. The rule is short, and the page tells it to the person: each thing has a reason, and nothing else decides.
type near struct {
	ways
	web      *ui.Web
	tags     *tag.Service
	cards    ref.Lookup
	paths    *path.Service // nil when the site does not have it
	articles *blogweb.Web  // the same
	asked    *discuss.Service
	asks     *discussweb.Web // nil when the site does not have questions
	now      func() time.Time
}

// wrongTime is how long a concept stays after an exercise or a card that was wrong.
const wrongTime = 14 * 24 * time.Hour

// reason says why the timeline has the things about a concept or a section.
type reason struct {
	About ref.Ref
	Word  string  // near_step, near_need or near_wrong
	In    ref.Ref // the path or the book of the step
}

// study returns the current steps of a person, the concepts that they need, and the concepts that were wrong. A thing with two reasons has the first one.
func (n near) study(ctx context.Context, v access.Viewer) ([]reason, error) {
	var steps, needs, wrong []reason
	add := func(step, in ref.Ref) error {
		e, things, err := n.step(ctx, v, step)
		if err != nil || e == nil {
			return err
		}
		for _, x := range things {
			steps = append(steps, reason{x, "near_step", in})
		}
		for _, x := range things {
			if x.Kind == ref.Concept {
				for _, c := range e.Graph.Needs(x.Key[len(e.Info.Subject)+1:]) {
					needs = append(needs, reason{of(ref.Concept, e.Info.Subject, c), "near_need", in})
				}
			}
		}
		return nil
	}
	if n.paths != nil {
		list, err := n.paths.Active(ctx, v)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			if err := add(p.Next.Ref, ref.Of(ref.Path, p.ID)); err != nil {
				return nil, err
			}
		}
	}
	if n.known != nil {
		if len(steps) == 0 {
			next, book, err := n.reads(ctx, v)
			if err == nil && !next.IsZero() {
				err = add(next, book)
			}
			if err != nil {
				return nil, err
			}
		}
		list, err := n.known.Wrong(ctx, v, n.now().Add(-wrongTime))
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			wrong = append(wrong, reason{About: c, Word: "near_wrong"})
		}
	}
	var out []reason
	for _, r := range slices.Concat(steps, needs, wrong) {
		if !slices.ContainsFunc(out, func(o reason) bool { return o.About == r.About }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// reads returns the section that a person reads next in the last book, and the book.
func (n near) reads(ctx context.Context, v access.Viewer) (next, book ref.Ref, err error) {
	done, err := n.known.Sections(ctx, v)
	if err != nil {
		return next, book, err
	}
	sections := make([]ref.Ref, len(done))
	for i, d := range done {
		sections[i] = d.Section
	}
	books, err := n.content.Reading(ctx, sections)
	for _, b := range books {
		if !b.Next.IsZero() {
			return b.Next, b.Volume, err
		}
	}
	return next, book, err
}

// step returns what a step is about: a section with its concepts, or the concepts of an exercise. A step that is not in the books is about nothing here, and then the edition is nil.
func (n near) step(ctx context.Context, v access.Viewer, x ref.Ref) (*library.Edition, []ref.Ref, error) {
	if !slices.Contains(n.content.Kinds(), x.Kind) {
		return nil, nil, nil
	}
	f, e, err := present(ctx, n.content, x, noSection)
	if errs.KindOf(err) == errs.NotFound {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	subject := e.Info.Subject
	var out []ref.Ref
	add := func(section string) {
		out = append(out, of(ref.Section, subject, section))
		for _, c := range e.Defines(section) {
			out = append(out, of(ref.Concept, subject, c))
		}
	}
	switch f.Ref.Kind {
	case ref.Concept:
		out = append(out, f.Ref)
	case ref.Section:
		if p, ok := e.Section(f.Name); ok {
			add(p.Section.Path)
		}
	case ref.Volume:
		// The step is the first section that the person did not read.
		var all []ref.Ref
		for _, s := range library.Sections(e.Volume(f.Name)) {
			all = append(all, of(ref.Section, subject, s.Path))
		}
		read := map[ref.Ref]time.Time{}
		if n.known != nil {
			if read, err = n.known.WhenRead(ctx, v, all...); err != nil {
				return nil, nil, err
			}
		}
		for _, s := range all {
			if read[s].IsZero() {
				add(s.Key[len(subject)+1:])
				break
			}
		}
	case ref.Exercise:
		list, err := n.content.Ties(ctx, e, f.Name)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range list {
			out = append(out, of(ref.Concept, subject, t.Concept))
		}
	}
	return e, out, nil
}

// find returns a page of the timeline.
func (n near) find(r *http.Request, before id.ID) (postweb.Near, error) {
	var out postweb.Near
	ctx, v := r.Context(), access.From(r.Context())
	reasons, err := n.study(ctx, v)
	if err != nil {
		return out, err
	}
	place := map[ref.Ref]int{}
	about := make([]ref.Ref, len(reasons))
	for i, x := range reasons {
		about[i], place[x.About] = x.About, i
	}
	// A post keeps the name that a concept had when somebody wrote it.
	olds, err := n.content.Olds(ctx, about...)
	if err != nil {
		return out, err
	}
	about = about[:0]
	for old, now := range olds {
		about, place[old] = append(about, old), place[now]
	}
	kinds := []ref.Kind{ref.Post}
	if n.articles != nil {
		kinds = append(kinds, ref.Article)
	}
	if n.asks != nil {
		kinds = append(kinds, ref.Thread)
	}
	list, next, err := n.tags.Public(ctx, v, about, kinds, before)
	if err != nil {
		return out, err
	}
	out.Next = next

	var articles, asked []id.ID
	var names []ref.Ref
	first := make([]reason, len(list))
	for i, u := range list {
		best := len(reasons)
		for _, x := range u.About {
			best = min(best, place[x])
		}
		first[i] = reasons[best]
		names = append(names, first[i].About)
		if !first[i].In.IsZero() {
			names = append(names, first[i].In)
		}
		x, _ := u.Thing.ID()
		switch u.Thing.Kind {
		case ref.Article:
			articles = append(articles, x)
		case ref.Thread:
			asked = append(asked, x)
		}
	}
	cards, err := n.cards(ctx, names)
	if err != nil {
		return out, err
	}
	others := map[id.ID]template.HTML{}
	if len(articles) > 0 {
		if others, err = n.articles.Some(r, articles); err != nil {
			return out, err
		}
	}
	if len(asked) > 0 {
		threads, err := n.asked.Some(ctx, v, asked)
		if err != nil {
			return out, err
		}
		threads = slices.DeleteFunc(threads, func(t discuss.Thread) bool { return t.Kind != discuss.Question })
		shown, err := n.asks.Each(r, threads)
		if err != nil {
			return out, err
		}
		maps.Copy(others, shown)
	}
	for i, u := range list {
		why, err := n.web.Part(r, "why", struct {
			Word      string
			About, In template.HTML
		}{first[i].Word, link(cards[first[i].About]), link(cards[first[i].In])})
		if err != nil {
			return out, err
		}
		t := postweb.Thing{Why: why}
		x, _ := u.Thing.ID()
		if u.Thing.Kind == ref.Post {
			t.Post = x
		} else if t.Other = others[x]; t.Other == "" {
			continue // it is not public any more
		}
		out.Things = append(out.Things, t)
	}
	return out, nil
}

// link returns the title of a card in the middle of a sentence.
func link(c ref.Card) template.HTML {
	return template.HTML(`<a href="` + html.EscapeString(c.URL) + `">` + html.EscapeString(c.Title) + `</a>`) //nolint:gosec // both texts are escaped
}

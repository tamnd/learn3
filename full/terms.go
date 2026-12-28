package full

import (
	"context"
	"html/template"
	"net/http"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/ui"
)

// terms joins the tags with the concepts of the books.
type terms struct{ content *library.Service }

// fewTerms is how many concepts the search gives, and fewClose how many texts the page of a concept has about the concepts next to it.
const (
	fewTerms = 8
	fewClose = 5
)

// cards returns the cards of concepts that are in the books now.
func (t terms) cards(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	found, err := t.content.Find(ctx, refs, access.From(ctx).Lang)
	out := map[ref.Ref]ref.Card{}
	for r, f := range found {
		if f.Gone == "" {
			out[r] = f.Card
		}
	}
	return out, err
}

// find returns the concepts with these words in a name, or the ones that have exactly this name.
func (t terms) find(ctx context.Context, words string, exact bool) ([]ref.Card, error) {
	return t.look(ctx, nil, func(e *library.Edition) []ref.Ref {
		if exact {
			return e.Called(words)
		}
		return e.Search(words, 3*fewTerms, ref.Concept)
	})
}

// names returns the volumes and the concepts with these words in a name, and first the thing that has them as its label.
func (t terms) names(ctx context.Context, words string) ([]ref.Card, error) {
	var first []ref.Ref
	if x, ok := named(words, t.content.Subjects()); ok {
		first = []ref.Ref{x}
	}
	return t.look(ctx, first, func(e *library.Edition) []ref.Ref {
		return slices.DeleteFunc(e.Search(words, 3*fewTerms, ref.Volume, ref.Concept), func(x ref.Ref) bool { return slices.Contains(first, x) })
	})
}

// look returns the cards of some things and of the things that a function finds in the books of each subject.
func (t terms) look(ctx context.Context, refs []ref.Ref, find func(e *library.Edition) []ref.Ref) ([]ref.Card, error) {
	for _, subject := range t.content.Subjects() {
		e, err := t.content.Current(ctx, subject)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		refs = append(refs, find(e)...)
	}
	cards, err := t.cards(ctx, refs)
	defined, out := map[string]bool{}, make([]ref.Card, 0, len(refs))
	for _, c := range cards {
		defined[c.Title] = defined[c.Title] || c.Ref.Kind == ref.Concept && c.Subtitle != ""
	}
	for _, r := range refs {
		c, ok := cards[r]
		if !ok || len(out) == fewTerms {
			continue
		}
		// A person cannot tell two concepts with one name apart when no book defines the second one yet.
		if c.Ref.Kind == ref.Concept && c.Subtitle == "" && (defined[c.Title] || slices.ContainsFunc(out, func(o ref.Card) bool { return o.Title == c.Title })) {
			continue
		}
		out = append(out, c)
	}
	return out, err
}

// called returns the concepts with the name of a tag.
func (t terms) called(ctx context.Context, name string) ([]ref.Card, error) {
	return t.find(ctx, name, true)
}

// close returns the function for the part "Close to this" on the page of a concept: what other people wrote for everybody about the concepts next to it. A text that names the concept itself is not there: it is on the page already, or it is an article with only a link to the concept.
func (t terms) close(tags *tag.Service, kinds []ref.Kind, cards ref.Lookup, people func(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error), web *ui.Web) func(r *http.Request, concept ref.Ref, near []ref.Ref) (template.HTML, error) {
	type row struct {
		Card, About ref.Card
		By          access.Person
		At          time.Time
	}
	return func(r *http.Request, concept ref.Ref, near []ref.Ref) (template.HTML, error) {
		if len(near) == 0 {
			return "", nil
		}
		ctx := r.Context()
		now, err := t.content.Olds(ctx, append(slices.Clone(near), concept)...)
		if err != nil {
			return "", err
		}
		var about []ref.Ref
		for old := range now {
			about = append(about, old)
		}
		list, _, err := tags.Public(ctx, access.From(ctx), about, kinds, 0)
		if err != nil {
			return "", err
		}
		list = slices.DeleteFunc(list, func(u tag.Use) bool {
			return slices.ContainsFunc(u.About, func(x ref.Ref) bool { return now[x] == concept })
		})
		var refs []ref.Ref
		var ids []id.ID
		for _, u := range list {
			refs, ids = append(refs, u.Thing, now[u.About[0]]), append(ids, u.Author)
		}
		found, err := cards(ctx, refs)
		if err != nil {
			return "", err
		}
		who, err := people(ctx, ids)
		if err != nil {
			return "", err
		}
		var rows []row
		for _, u := range list {
			x := row{Card: found[u.Thing], About: found[now[u.About[0]]], By: who[u.Author], At: u.At}
			if x.Card.URL != "" && x.About.URL != "" && len(rows) < fewClose {
				rows = append(rows, x)
			}
		}
		if len(rows) == 0 {
			return "", nil
		}
		return web.Part(r, "close", rows)
	}
}

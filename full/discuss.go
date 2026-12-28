package full

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/ref"
)

// The functions here give the other features to the questions.

// helped says how many people gave each answer the mark "This helped me".
func helped(ctx context.Context, reactions *react.Service, answers []ref.Ref) (map[ref.Ref]int, error) {
	all, err := reactions.Counts(ctx, access.From(ctx), answers...)
	out := make(map[ref.Ref]int, len(all))
	for x, list := range all {
		for _, c := range list {
			if c.What == react.Helped {
				out[x] = c.N
			}
		}
	}
	return out, err
}

// inside returns all names of a thing. For a section it also has the names of the theorems and the exercises in it, so the page of a section shows the questions about these too.
func inside(content *library.Service) func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error) {
	return func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error) {
		if thing.Kind != ref.Section {
			return content.Names(ctx, thing)
		}
		f, e, err := present(ctx, content, thing, noSection)
		if errs.KindOf(err) == errs.NotFound {
			// The section is not in the current edition, and a question about it is still there.
			return content.Names(ctx, thing)
		}
		if err != nil {
			return nil, err
		}
		items, err := content.Items(ctx, e, f.Name)
		if err != nil {
			return nil, err
		}
		all := []ref.Ref{thing, f.Ref}
		for _, i := range items {
			if x, ok := doc.Label(i.Label, e.Info.Subject); ok {
				all = append(all, x)
			}
		}
		names, err := content.Olds(ctx, all...)
		return slices.SortedFunc(maps.Keys(names), func(a, b ref.Ref) int { return strings.Compare(a.String(), b.String()) }), err
	}
}

// work returns the last text of the viewer about an exercise for the form of a question.
func work(exercises *practice.Service) func(r *http.Request, exercise ref.Ref) (string, error) {
	return func(r *http.Request, exercise ref.Ref) (string, error) {
		list, err := exercises.History(r.Context(), access.From(r.Context()), exercise)
		for _, a := range list {
			if strings.TrimSpace(a.Text) != "" {
				return a.Text, err
			}
		}
		return "", err
	}
}

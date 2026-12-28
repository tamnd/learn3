package full

import (
	"context"
	"errors"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/search"
	"github.com/tamnd/learn3/tag"
)

// shelves gives the books to the search.
func shelves(content *library.Service) *search.Books {
	return &search.Books{
		// The number of an edition and not its name, because a pack can come again with the same name.
		Editions: func(ctx context.Context) (map[string]string, error) {
			out := map[string]string{}
			for _, subject := range content.Subjects() {
				e, err := content.Current(ctx, subject)
				if errs.KindOf(err) == errs.NotFound {
					continue
				}
				if err != nil {
					return nil, err
				}
				out[subject] = e.ID.String()
			}
			return out, nil
		},
		Texts: func(ctx context.Context, subject, edition string, from int) ([]access.Text, int, error) {
			e, err := content.Current(ctx, subject)
			if err != nil {
				return nil, 0, err
			}
			if e.ID.String() != edition {
				return nil, 0, errors.New("the books have a new edition now")
			}
			return content.Texts(ctx, e, from)
		},
	}
}

// called finds things by their names: a person as "@kim", a tag as "#rank", a label as "exr:rank", and the volumes and the concepts of the books. The kinds are the ones that can have tags.
func called(tags *tag.Service, kinds []ref.Kind, cards ref.Lookup, book terms) func(ctx context.Context, words string) ([]ref.Card, error) {
	return func(ctx context.Context, words string) ([]ref.Card, error) {
		words = strings.TrimSpace(words)
		if strings.HasPrefix(words, "@") {
			who := ref.Ref{Kind: ref.User, Key: strings.ToLower(words)}
			found, err := cards(ctx, []ref.Ref{who})
			if c := found[who]; c.URL != "" {
				return []ref.Card{c}, err
			}
			return nil, err
		}
		if name, ok := strings.CutPrefix(words, "#"); ok && tags != nil {
			t, err := tag.Read(name)
			if err != nil {
				return nil, nil //nolint:nilerr // these words are not a tag, so no tag has this name
			}
			for _, k := range kinds {
				used, _, err := tags.Objects(ctx, access.From(ctx), []ref.Ref{t}, k, 0)
				if err != nil {
					return nil, err
				}
				if len(used) > 0 {
					return []ref.Card{{Ref: t, Title: "#" + t.Key, URL: "/tags/" + t.Key}}, nil
				}
			}
			return nil, nil
		}
		if book.content == nil {
			return nil, nil
		}
		return book.names(ctx, words)
	}
}

package full

import (
	"net/http"
	"strings"

	"github.com/tamnd/learn3/ref"
)

// located finds the thing of an address. An address says almost what its thing is, so it gives a few references, and the right one is the one whose card has the same address.
func located(cards ref.Lookup) func(r *http.Request, path string) (ref.Ref, bool, error) {
	return func(r *http.Request, path string) (thing ref.Ref, ok bool, err error) {
		var maybe []ref.Ref
		add := func(kind ref.Kind, key string) {
			if x, err := ref.Parse(string(kind) + ":" + key); err == nil {
				maybe = append(maybe, x)
			}
		}
		key := strings.TrimPrefix(path, "/")
		if id, ok := strings.CutPrefix(key, "paths/"); ok {
			add(ref.Path, id)
		}
		if parts := strings.Split(key, "/"); len(parts) == 3 && parts[1] == "concepts" {
			add(ref.Concept, parts[0]+"/"+parts[2])
		}
		add(ref.Volume, key)
		add(ref.Section, key)
		found, err := cards(r.Context(), maybe)
		if err != nil {
			return thing, false, err
		}
		for _, x := range maybe {
			if c, ok := found[x]; ok && c.URL == path {
				return x, true, nil
			}
		}
		return thing, false, nil
	}
}

// Package tagapi has the JSON routes of tags and of the concepts that people write about. The route for the posts with a tag is in postapi.
package tagapi

import (
	"context"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
)

// Read is the scope of the routes for API tokens.
const Read = "tags:read"

// Options connects the routes with other features.
type Options struct {
	// Find returns the concepts of the books with some words in a name, in any language, the best ones first. With exact, it returns only the concepts that have this name. Without it, the site has no route for this.
	Find func(ctx context.Context, words string, exact bool) ([]ref.Card, error)

	// Subject is the subject of a link that does not name one, as "math".
	Subject string
}

// API is the feature with the routes.
type API struct {
	s   *tag.Service
	opt Options
}

// New returns the routes for a service.
func New(s *tag.Service, opt Options) *API { return &API{s, opt} }

// Name returns "tag.api".
func (a *API) Name() string { return "tag.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read := httpx.Scope(Read)
	m.JSON[httpx.None, httpx.List[tag.Tag]]("GET /api/v1/tags", a.recent, read, httpx.Summary("The tags that people used in the last 30 days, the last one first"))
	m.JSON[httpx.None, httpx.List[tag.Concept]]("GET /api/v1/concepts", a.concepts, read, httpx.Summary("The concepts of the books that people wrote about in the last 30 days, the last one first"))
	if a.opt.Find != nil {
		m.JSON[findReq, httpx.List[Found]]("GET /api/v1/concepts/find", a.find, read, httpx.Summary("The concepts of the books with some words in a name, in any language. With exact=true: only the ones that have this name"))
	}
}

func (a *API) recent(ctx context.Context, _ httpx.None) (out httpx.List[tag.Tag], err error) {
	out.Items, err = a.s.Recent(ctx, access.From(ctx))
	return out, err
}

func (a *API) concepts(ctx context.Context, _ httpx.None) (out httpx.List[tag.Concept], err error) {
	out.Items, err = a.s.Concepts(ctx, access.From(ctx))
	return out, err
}

type findReq struct {
	Words string `query:"words" json:"-"`
	Exact bool   `query:"exact" json:"-"`
}

// Found is a concept of the books.
type Found struct {
	Ref   ref.Ref `json:"ref"`
	Write string  `json:"write"` // the link to it in a text, as "[[rank]]"
	Title string  `json:"title"`
	Place string  `json:"place"` // the volume that defines it, for concepts with the same name
	URL   string  `json:"url"`
}

func (a *API) find(ctx context.Context, q findReq) (httpx.List[Found], error) {
	cards, err := a.opt.Find(ctx, q.Words, q.Exact)
	out := httpx.List[Found]{Items: make([]Found, len(cards))}
	for i, c := range cards {
		out.Items[i] = Found{Ref: c.Ref, Write: "[[" + strings.TrimPrefix(c.Ref.Key, a.opt.Subject+"/") + "]]", Title: c.Title, Place: c.Subtitle, URL: c.URL}
	}
	return out, err
}

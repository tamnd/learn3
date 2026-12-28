// Package searchapi has the JSON route of the search.
package searchapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/search"
)

// Read is the scope of the route for API tokens. The results have parts of all texts that the person can read, also of private notes.
const Read = "search:read"

// API is the feature with the route.
type API struct{ s *search.Service }

// New returns the route for a service.
func New(s *search.Service) *API { return &API{s} }

// Name returns "search.api".
func (a *API) Name() string { return "search.api" }

// Routes adds the route.
func (a *API) Routes(m *httpx.Mux) {
	m.JSON[query, search.Found]("GET /api/v1/search", a.search, httpx.Scope(Read), httpx.Cost(3),
		httpx.Summary("The books, the notes and the other texts with some words. The parameter in is empty for the first results of each part, or one of books, yours and others for all pages of this part"))
}

type query struct {
	Q    string       `query:"q" json:"-"`
	In   search.Group `query:"in" json:"-"`
	Page int          `query:"page" json:"-"`
}

func (a *API) search(ctx context.Context, q query) (search.Found, error) {
	return a.s.Search(ctx, access.From(ctx), search.Query{Words: q.Q, In: q.In, Page: q.Page})
}

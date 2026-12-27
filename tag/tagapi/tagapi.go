// Package tagapi has the JSON route of free tags. The route for the posts with a tag is in postapi.
package tagapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/tag"
)

// Read is the scope of the route for API tokens.
const Read = "tags:read"

// API is the feature with the route.
type API struct{ s *tag.Service }

// New returns the route for a service.
func New(s *tag.Service) *API { return &API{s} }

// Name returns "tag.api".
func (a *API) Name() string { return "tag.api" }

// Routes adds the route.
func (a *API) Routes(m *httpx.Mux) {
	m.JSON[httpx.None, httpx.List[tag.Tag]]("GET /api/v1/tags", a.recent, httpx.Scope(Read), httpx.Summary("The tags that people used in the last 30 days, the last one first"))
}

func (a *API) recent(ctx context.Context, _ httpx.None) (out httpx.List[tag.Tag], err error) {
	out.Items, err = a.s.Recent(ctx, access.From(ctx))
	return out, err
}

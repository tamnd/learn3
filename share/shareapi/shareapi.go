// Package shareapi has the JSON routes of the links to the cards that a person shared.
package shareapi

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share"
)

// The scopes of the routes for API tokens.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *share.Service }

// New returns the routes for a service.
func New(s *share.Service) *API { return &API{s} }

// Name returns "share.api".
func (a *API) Name() string { return "share.api" }

// Routes adds the routes. A program cannot make a link, because a person looks at a card before other people see it.
func (a *API) Routes(m *httpx.Mux) {
	m.JSON[httpx.None, httpx.List[link]]("GET /api/v1/share/links", a.list, httpx.Scope(Read), httpx.Summary("The cards that you shared with a link, the newest first. The address of a link is not in the answer, because the site does not store it"))
	m.JSON[one, httpx.None]("DELETE /api/v1/share/links/{id}", a.remove, httpx.Scope(Write), httpx.Summary("Turn a link off. It does not work again"))
}

// link is one line of the list. The cover and the squares are only for the pages.
type link struct {
	ID     id.ID      `json:"id"`
	Kind   share.Kind `json:"kind"`
	About  ref.Ref    `json:"about,omitzero"`
	Title  string     `json:"title"`
	Above  string     `json:"above,omitzero"`
	Under  string     `json:"under,omitzero"`
	Facts  string     `json:"facts,omitzero"`
	Named  bool       `json:"named"`
	Closed bool       `json:"closed,omitzero"`
	Made   time.Time  `json:"made"`
}

type one struct {
	ID id.ID `path:"id" json:"-"`
}

func (a *API) list(ctx context.Context, _ httpx.None) (out httpx.List[link], err error) {
	list, err := a.s.Links(ctx, access.From(ctx))
	out.Items = make([]link, len(list))
	for i, l := range list {
		c := l.Card
		out.Items[i] = link{l.ID, c.Kind, c.About, c.Title, c.Above, c.Under, c.Facts, c.Named, l.Closed, l.Made()}
	}
	return out, err
}

func (a *API) remove(ctx context.Context, r one) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

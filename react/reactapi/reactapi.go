// Package reactapi has the JSON routes of reactions.
package reactapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/react"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens.
const (
	Read  = "reactions:read"
	Write = "reactions:write"
)

// API is the feature with the routes.
type API struct{ s *react.Service }

// New returns the routes for a service.
func New(s *react.Service) *API { return &API{s} }

// Name returns "react.api".
func (a *API) Name() string { return "react.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[thing, httpx.List[react.Count]]("GET /api/v1/reactions", a.counts, read, httpx.Summary("How many people reacted to a thing, as object=post:01k3v9q2m7xa4"))
	m.JSON[thing, httpx.List[react.Who]]("GET /api/v1/reactions/people", a.who, read, httpx.Summary("Who reacted to a thing. Only its author sees whom it helped"))
	m.JSON[mark, httpx.List[react.Count]]("PUT /api/v1/reactions", a.add, write, httpx.Summary("React to a thing with an emoji of this site, or with helped"))
	m.JSON[gone, httpx.List[react.Count]]("DELETE /api/v1/reactions", a.remove, write, httpx.Summary("Take a reaction back"))
}

type thing struct {
	Object ref.Ref `query:"object" json:"-"`
}

type mark struct {
	Object ref.Ref `json:"object"`
	What   string  `json:"what"`
}

type gone struct {
	Object ref.Ref `query:"object" json:"-"`
	What   string  `query:"what" json:"-"`
}

func (a *API) list(ctx context.Context, object ref.Ref) (out httpx.List[react.Count], err error) {
	all, err := a.s.Counts(ctx, access.From(ctx), object)
	out.Items = append([]react.Count{}, all[object]...)
	return out, err
}

func (a *API) counts(ctx context.Context, r thing) (out httpx.List[react.Count], err error) {
	if _, err := a.s.Thing(ctx, access.From(ctx), r.Object); err != nil {
		return out, err
	}
	return a.list(ctx, r.Object)
}

func (a *API) who(ctx context.Context, r thing) (out httpx.List[react.Who], err error) {
	out.Items, err = a.s.Who(ctx, access.From(ctx), r.Object)
	return out, err
}

func (a *API) add(ctx context.Context, r mark) (out httpx.List[react.Count], err error) {
	if err := a.s.Add(ctx, access.From(ctx), r.Object, r.What); err != nil {
		return out, err
	}
	return a.list(ctx, r.Object)
}

func (a *API) remove(ctx context.Context, r gone) (out httpx.List[react.Count], err error) {
	if err := a.s.Remove(ctx, access.From(ctx), r.Object, r.What); err != nil {
		return out, err
	}
	// The person can take a reaction back when they cannot see the thing any more, but then the answer has no numbers.
	if _, err := a.s.Thing(ctx, access.From(ctx), r.Object); err != nil {
		return httpx.List[react.Count]{Items: []react.Count{}}, nil //nolint:nilerr // the reaction is gone, and this is what the person asked for
	}
	return a.list(ctx, r.Object)
}

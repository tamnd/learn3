// Package wantapi has the JSON routes of what a person wants to learn, and of the books that they learned.
package wantapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/want"
)

// The scopes of the routes for API tokens.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *want.Service }

// New returns the routes for a service.
func New(s *want.Service) *API { return &API{s} }

// Name returns "want.api".
func (a *API) Name() string { return "want.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[httpx.None, httpx.List[want.Item]]("GET /api/v1/want", a.list, read, httpx.Summary("What you want to learn, in your order"))
	m.JSON[want.Draft, want.Item]("POST /api/v1/want", a.add, write, httpx.Status(http.StatusCreated), httpx.Summary("Put a thing of the site on your list, or a title of your own with an address"))
	m.JSON[move, httpx.None]("PUT /api/v1/want/{id}", a.move, write, httpx.Summary("Put a thing at the start of your list with \"first\", or at its end with \"last\""))
	m.JSON[one, httpx.None]("DELETE /api/v1/want/{id}", a.remove, write, httpx.Summary("Take a thing off your list"))
	if a.s.Sends() {
		m.JSON[httpx.None, httpx.List[want.Offer]]("GET /api/v1/want/offers", a.offers, read, httpx.Summary("The things that other people sent to you for your list. To take one, put it on your list"))
		m.JSON[sent, httpx.None]("POST /api/v1/want/offers", a.send, write, httpx.Summary("Send a thing of the site to somebody who follows you and whom you follow, or to a member of one of your groups"))
		m.JSON[gone, httpx.None]("DELETE /api/v1/want/offers", a.refuse, write, httpx.Summary("Say no to a thing that somebody sent to you. They do not hear about it"))
	}
	m.JSON[httpx.None, httpx.List[want.Learned]]("GET /api/v1/learned", a.learned, read, httpx.Summary("The books that you learned, the last one first"))
	m.JSON[book, httpx.None]("POST /api/v1/learned", a.learn, write, httpx.Summary("Say that you learned a book, or that you learn it again"))
	m.JSON[gone, httpx.None]("DELETE /api/v1/learned", a.forget, write, httpx.Summary("Take back that you learned a book"))
	m.JSON[httpx.None, shown]("GET /api/v1/learned/readers", a.shown, read, httpx.Summary("Who can see the books that you learned and that you read now: \"me\", \"followers\" or \"everybody\""))
	m.JSON[shown, httpx.None]("PUT /api/v1/learned/readers", a.show, write, httpx.Summary("Choose who can see them"))
}

type one struct {
	ID id.ID `path:"id" json:"-"`
}

type move struct {
	ID id.ID  `path:"id" json:"-"`
	To string `json:"to"`
}

type book struct {
	Object ref.Ref `json:"object"`
	Again  bool    `json:"again,omitzero"`
}

type gone struct {
	Object ref.Ref `query:"object" json:"-"`
}

func (a *API) list(ctx context.Context, _ httpx.None) (out httpx.List[want.Item], err error) {
	out.Items, err = a.s.List(ctx, access.From(ctx))
	return out, err
}

func (a *API) add(ctx context.Context, d want.Draft) (want.Item, error) {
	return a.s.Add(ctx, access.From(ctx), d)
}

func (a *API) move(ctx context.Context, r move) (httpx.None, error) {
	if r.To != "first" && r.To != "last" {
		return httpx.None{}, errs.Field("to", "write %q or %q", "first", "last")
	}
	return httpx.None{}, a.s.Move(ctx, access.From(ctx), r.ID, r.To == "first")
}

func (a *API) remove(ctx context.Context, r one) (httpx.None, error) {
	return httpx.None{}, a.s.Remove(ctx, access.From(ctx), r.ID)
}

type sent struct {
	Object ref.Ref `json:"object"`
	To     string  `json:"to"` // a handle
}

func (a *API) offers(ctx context.Context, _ httpx.None) (out httpx.List[want.Offer], err error) {
	out.Items, err = a.s.Offers(ctx, access.From(ctx))
	return out, err
}

func (a *API) send(ctx context.Context, r sent) (httpx.None, error) {
	return httpx.None{}, a.s.SendTo(ctx, access.From(ctx), r.Object, r.To)
}

func (a *API) refuse(ctx context.Context, r gone) (httpx.None, error) {
	return httpx.None{}, a.s.Refuse(ctx, access.From(ctx), r.Object)
}

func (a *API) learned(ctx context.Context, _ httpx.None) (out httpx.List[want.Learned], err error) {
	out.Items, err = a.s.Learned(ctx, access.From(ctx))
	return out, err
}

func (a *API) learn(ctx context.Context, r book) (httpx.None, error) {
	if r.Again {
		return httpx.None{}, a.s.Again(ctx, access.From(ctx), r.Object)
	}
	return httpx.None{}, a.s.Learn(ctx, access.From(ctx), r.Object)
}

func (a *API) forget(ctx context.Context, r gone) (httpx.None, error) {
	return httpx.None{}, a.s.Forget(ctx, access.From(ctx), r.Object)
}

type shown struct {
	Who want.Readers `json:"who"`
}

func (a *API) shown(ctx context.Context, _ httpx.None) (out shown, err error) {
	out.Who, err = a.s.Readers(ctx, access.From(ctx))
	return out, err
}

func (a *API) show(ctx context.Context, r shown) (httpx.None, error) {
	return httpx.None{}, a.s.Show(ctx, access.From(ctx), r.Who)
}

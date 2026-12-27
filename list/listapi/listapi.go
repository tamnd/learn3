// Package listapi has the JSON routes of lists of people. The route for the posts of a list is in postapi.
package listapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/list"
)

// The scopes of the routes for API tokens.
const (
	Read  = "lists:read"
	Write = "lists:write"
)

// Find returns the person with a handle, as account.Service.Find does.
type Find func(ctx context.Context, handle string) (id.ID, error)

// API is the feature with the routes.
type API struct {
	s    *list.Service
	find Find
}

// New returns the routes for a service.
func New(s *list.Service, find Find) *API { return &API{s, find} }

// Name returns "list.api".
func (a *API) Name() string { return "list.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[whichReq, httpx.List[list.List]]("GET /api/v1/lists", a.lists, httpx.Member(), read, httpx.Summary("Your lists, or with the parameter which: followed for the lists that you follow, with for the public lists that you are on"))
	m.JSON[list.Draft, list.List]("POST /api/v1/lists", a.create, write, httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Make a list"))
	m.JSON[listReq, list.List]("GET /api/v1/lists/{id}", a.get, read, httpx.Summary("One list"))
	m.JSON[editReq, list.List]("PATCH /api/v1/lists/{id}", a.edit, write, httpx.Summary("Change a list. When it becomes private, nobody else follows it any more"))
	m.JSON[listReq, httpx.None]("DELETE /api/v1/lists/{id}", a.delete, write, httpx.Summary("Delete a list"))
	m.JSON[listReq, httpx.List[access.Person]]("GET /api/v1/lists/{id}/people", a.people, read, httpx.Summary("The people on a list, the last one first"))
	m.JSON[memberReq, httpx.None]("PUT /api/v1/lists/{id}/people/{handle}", a.add, write, httpx.Summary("Put a person on your list"))
	m.JSON[memberReq, httpx.None]("DELETE /api/v1/lists/{id}/people/{handle}", a.remove, write, httpx.Summary("Take a person off your list, or yourself off the list of another person"))
	m.JSON[listReq, httpx.None]("PUT /api/v1/lists/{id}/follow", a.follow, write, httpx.Summary("Follow a public list"))
	m.JSON[listReq, httpx.None]("DELETE /api/v1/lists/{id}/follow", a.unfollow, write, httpx.Summary("Do not follow a list any more"))
	m.JSON[personReq, httpx.List[list.List]]("GET /api/v1/people/{handle}/lists", a.of, read, httpx.Summary("The lists of a person that you can see"))
}

type whichReq struct {
	Which string `query:"which" json:"-"`
}

type listReq struct {
	ID id.ID `path:"id" json:"-"`
}

type editReq struct {
	listReq
	list.Edit
}

type personReq struct {
	Handle string `path:"handle" json:"-"`
}

type memberReq struct {
	listReq
	personReq
}

func (a *API) lists(ctx context.Context, r whichReq) (out httpx.List[list.List], err error) {
	v := access.From(ctx)
	switch r.Which {
	case "":
		out.Items, err = a.s.Of(ctx, v, v.User)
	case "followed":
		out.Items, err = a.s.Followed(ctx, v)
	case "with":
		out.Items, err = a.s.With(ctx, v)
	default:
		err = errs.Field("which", "the parameter which is followed or with")
	}
	return out, err
}

func (a *API) create(ctx context.Context, d list.Draft) (list.List, error) {
	return a.s.Create(ctx, access.From(ctx), d)
}

func (a *API) get(ctx context.Context, r listReq) (list.List, error) {
	return a.s.Get(ctx, access.From(ctx), r.ID)
}

func (a *API) edit(ctx context.Context, r editReq) (list.List, error) {
	return a.s.Edit(ctx, access.From(ctx), r.ID, r.Edit)
}

func (a *API) delete(ctx context.Context, r listReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) people(ctx context.Context, r listReq) (out httpx.List[access.Person], err error) {
	out.Items, err = a.s.People(ctx, access.From(ctx), r.ID)
	return out, err
}

func (a *API) add(ctx context.Context, r memberReq) (httpx.None, error) {
	person, err := a.find(ctx, r.Handle)
	if err != nil {
		return httpx.None{}, err
	}
	return httpx.None{}, a.s.Add(ctx, access.From(ctx), r.ID, person)
}

func (a *API) remove(ctx context.Context, r memberReq) (httpx.None, error) {
	person, err := a.find(ctx, r.Handle)
	if err != nil {
		return httpx.None{}, err
	}
	return httpx.None{}, a.s.Remove(ctx, access.From(ctx), r.ID, person)
}

func (a *API) follow(ctx context.Context, r listReq) (httpx.None, error) {
	return httpx.None{}, a.s.Follow(ctx, access.From(ctx), r.ID)
}

func (a *API) unfollow(ctx context.Context, r listReq) (httpx.None, error) {
	return httpx.None{}, a.s.Unfollow(ctx, access.From(ctx), r.ID)
}

func (a *API) of(ctx context.Context, r personReq) (out httpx.List[list.List], err error) {
	person, err := a.find(ctx, r.Handle)
	if err != nil {
		return out, err
	}
	out.Items, err = a.s.Of(ctx, access.From(ctx), person)
	return out, err
}

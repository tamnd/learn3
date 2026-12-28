// Package pathapi has the JSON routes of the paths to a goal.
package pathapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens. All features about the study of a person share them.
const (
	Read  = "study:read"
	Write = "study:write"
)

// maxBody is enough for the largest path with some words at each step.
const maxBody = 2 << 20

// API is the feature with the routes.
type API struct{ s *path.Service }

// New returns the routes for a service.
func New(s *path.Service) *API { return &API{s} }

// Name returns "path.api".
func (a *API) Name() string { return "path.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[httpx.None, httpx.List[path.Path]]("GET /api/v1/paths", a.mine, httpx.Member(), read, httpx.Summary("Your paths without their steps. The ones that you put away are at the end"))
	m.JSON[path.Change, path.Path]("POST /api/v1/paths", a.make, write, httpx.MaxBody(maxBody), httpx.Status(http.StatusCreated), httpx.Summary("Make a path. It needs a title. The steps can come from the route paths/way. With channel, the path is the plan of this channel"))
	m.JSON[publicReq, httpx.List[path.Path]]("GET /api/v1/paths/public", a.public, read, httpx.Summary("The public paths without their steps, the newest first. With the parameter by: only the paths of the person with this id"))
	m.JSON[wayReq, path.Way]("GET /api/v1/paths/way", a.way, read, httpx.Summary("Find the steps from what you know to a goal. Nothing is stored. The parameter goal can be there more than one time. With the parameter before=true, a goal that is a book also gets what its reader has to know first"))
	m.JSON[httpx.None, httpx.List[path.Path]]("GET /api/v1/plans", a.plans, httpx.Member(), read, httpx.Summary("The plans of your groups with their steps, without the plans that you finished"))
	m.JSON[planReq, path.Path]("GET /api/v1/plans/{channel}", a.plan, read, httpx.Summary("The plan in one channel of a group. It is a path, so the other routes of a path work with its id"))
	m.JSON[oneReq, path.Path]("GET /api/v1/paths/{id}", a.get, read, httpx.Summary("One path with its steps, and which of them you did"))
	m.JSON[changeReq, path.Path]("PATCH /api/v1/paths/{id}", a.change, write, httpx.MaxBody(maxBody), httpx.Summary("Change a path of yours, or the plan of a group. A field that you do not send stays as it is. The steps are all steps in their new order, and they need the version that you read"))
	m.JSON[oneReq, httpx.None]("DELETE /api/v1/paths/{id}", a.delete, write, httpx.Summary("Delete a path"))
	m.JSON[takeReq, path.Path]("POST /api/v1/paths/{id}/copy", a.take, write, httpx.Status(http.StatusCreated), httpx.Summary("Make your own copy of a path that you can read. With the parameter channel, the copy is the plan of this channel"))
	m.JSON[stepReq, httpx.None]("PUT /api/v1/paths/{id}/steps/{step}/tick", a.tick, write, httpx.Summary("Say that you did a step, or that you leave it out"))
	m.JSON[stepReq, httpx.None]("DELETE /api/v1/paths/{id}/steps/{step}/tick", a.untick, write, httpx.Summary("Take a tick away"))
}

type oneReq struct {
	ID id.ID `path:"id" json:"-"`
}

type takeReq struct {
	oneReq
	Channel id.ID `query:"channel" json:"-"`
}

type planReq struct {
	Channel id.ID `path:"channel" json:"-"`
}

type publicReq struct {
	By     id.ID `query:"by" json:"-"`
	Before id.ID `query:"before" json:"-"`
}

type wayReq struct {
	Goals  []string `query:"goal" json:"-"`
	Before bool     `query:"before" json:"-"`
}

type changeReq struct {
	oneReq
	path.Change
}

type stepReq struct {
	oneReq
	Step int `path:"step" json:"-"`
}

func (a *API) mine(ctx context.Context, _ httpx.None) (out httpx.List[path.Path], err error) {
	out.Items, err = a.s.Mine(ctx, access.From(ctx))
	return out, err
}

func (a *API) plans(ctx context.Context, _ httpx.None) (out httpx.List[path.Path], err error) {
	out.Items, err = a.s.Plans(ctx, access.From(ctx))
	return out, err
}

func (a *API) plan(ctx context.Context, r planReq) (path.Path, error) {
	_, p, err := a.s.Plan(ctx, access.From(ctx), r.Channel)
	if err == nil && p == nil {
		err = errs.New(errs.NotFound, "this channel has no plan yet")
	}
	if err != nil {
		return path.Path{}, err
	}
	return *p, nil
}

func (a *API) public(ctx context.Context, r publicReq) (out httpx.List[path.Path], err error) {
	list, err := a.s.Public(ctx, access.From(ctx), r.By, r.Before)
	if list.Next != 0 {
		out.Next = list.Next.String()
	}
	out.Items = list.Paths
	return out, err
}

func (a *API) way(ctx context.Context, r wayReq) (path.Way, error) {
	var goals []ref.Ref
	for _, text := range r.Goals {
		x, err := ref.Parse(text)
		if err != nil {
			return path.Way{}, errs.Field("goals", "there is nothing with the name %s", text)
		}
		goals = append(goals, x)
	}
	return a.s.Way(ctx, access.From(ctx), r.Before, goals...)
}

func (a *API) make(ctx context.Context, r path.Change) (path.Path, error) {
	return a.s.Make(ctx, access.From(ctx), r)
}

func (a *API) get(ctx context.Context, r oneReq) (path.Path, error) {
	return a.s.Get(ctx, access.From(ctx), r.ID)
}

func (a *API) change(ctx context.Context, r changeReq) (path.Path, error) {
	return a.s.Change(ctx, access.From(ctx), r.ID, r.Change)
}

func (a *API) delete(ctx context.Context, r oneReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) take(ctx context.Context, r takeReq) (path.Path, error) {
	return a.s.Take(ctx, access.From(ctx), r.ID, r.Channel)
}

func (a *API) tick(ctx context.Context, r stepReq) (httpx.None, error) {
	return httpx.None{}, a.s.Tick(ctx, access.From(ctx), r.ID, r.Step, true)
}

func (a *API) untick(ctx context.Context, r stepReq) (httpx.None, error) {
	return httpx.None{}, a.s.Tick(ctx, access.From(ctx), r.ID, r.Step, false)
}

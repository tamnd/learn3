// Package progressapi has the JSON routes of what a person read and knows.
package progressapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens. All features about the study of a person share them.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *progress.Service }

// New returns the routes for a service.
func New(s *progress.Service) *API { return &API{s} }

// Name returns "progress.api".
func (a *API) Name() string { return "progress.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[httpx.None, httpx.List[progress.Done]]("GET /api/v1/progress/sections", a.sections, httpx.Member(), read, httpx.Summary("The sections that you read, the last one first"))
	m.JSON[sectionReq, httpx.None]("PUT /api/v1/progress/sections", a.finish, write, httpx.Summary("Say that you read a section"))
	m.JSON[undoReq, httpx.None]("DELETE /api/v1/progress/sections", a.undo, write, httpx.Summary("Take back that you read a section"))
	m.JSON[conceptReq, httpx.List[progress.Concept]]("GET /api/v1/progress/concepts", a.concepts, httpx.Member(), read, httpx.Summary("The concepts that you met, each with its state. With the parameter concept: this concept with the reasons for its state"))
	m.JSON[sayReq, progress.Concept]("PUT /api/v1/progress/concepts", a.say, write, httpx.Summary("Say what you know of a concept: can when you can do it, seen when you have seen it, or new"))
	m.JSON[evidenceReq, httpx.None]("DELETE /api/v1/progress/evidence/{id}", a.remove, write, httpx.Summary("Take away one reason for the state of a concept"))
}

type sectionReq struct {
	Section ref.Ref `json:"section"`
}

// undoReq has the section in the query, because a DELETE has no body.
type undoReq struct {
	Section string `query:"section" json:"-"`
}

type conceptReq struct {
	Concept string `query:"concept" json:"-"`
}

type sayReq struct {
	Concept ref.Ref         `json:"concept"`
	Answer  progress.Answer `json:"answer"`
}

type evidenceReq struct {
	ID id.ID `path:"id" json:"-"`
}

func (a *API) sections(ctx context.Context, _ httpx.None) (out httpx.List[progress.Done], err error) {
	out.Items, err = a.s.Sections(ctx, access.From(ctx))
	return out, err
}

func (a *API) finish(ctx context.Context, r sectionReq) (httpx.None, error) {
	return httpx.None{}, a.s.Finish(ctx, access.From(ctx), r.Section)
}

func (a *API) undo(ctx context.Context, r undoReq) (httpx.None, error) {
	x, err := ref.Parse(r.Section)
	if err != nil {
		return httpx.None{}, errs.New(errs.NotFound, "there is no such section")
	}
	return httpx.None{}, a.s.Undo(ctx, access.From(ctx), x)
}

func (a *API) concepts(ctx context.Context, r conceptReq) (out httpx.List[progress.Concept], err error) {
	if r.Concept == "" {
		out.Items, err = a.s.All(ctx, access.From(ctx))
		return out, err
	}
	x, err := ref.Parse(r.Concept)
	if err != nil {
		return out, errs.New(errs.NotFound, "there is no such concept")
	}
	c, err := a.s.Get(ctx, access.From(ctx), x)
	out.Items = []progress.Concept{c}
	return out, err
}

func (a *API) say(ctx context.Context, r sayReq) (progress.Concept, error) {
	v := access.From(ctx)
	if err := a.s.Say(ctx, v, r.Concept, r.Answer); err != nil {
		return progress.Concept{}, err
	}
	return a.s.Get(ctx, v, r.Concept)
}

func (a *API) remove(ctx context.Context, r evidenceReq) (httpx.None, error) {
	return httpx.None{}, a.s.Remove(ctx, access.From(ctx), r.ID)
}

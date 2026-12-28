// Package practiceapi has the JSON routes of the work on exercises.
package practiceapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens. All features about the study of a person share them.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *practice.Service }

// New returns the routes for a service.
func New(s *practice.Service) *API { return &API{s} }

// Name returns "practice.api".
func (a *API) Name() string { return "practice.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[listReq, httpx.List[practice.Attempt]]("GET /api/v1/practice", a.list, httpx.Member(), read, httpx.Summary("Your attempts at exercises, the newest first and without the texts. With the parameter exercise: all attempts at this exercise with their texts. With the parameter which: open for those that you did not finish, again for the exercises that you did not solve yet"))
	m.JSON[doReq, practice.Attempt]("POST /api/v1/practice", a.do, write, httpx.Summary("Work on an exercise: save the text, and with the field do open the hint, compare your text with the solution, say that your work is on paper, or look at the solution with no try"))
	m.JSON[oneReq, practice.Attempt]("GET /api/v1/practice/{id}", a.get, httpx.Member(), read, httpx.Summary("One attempt with its text"))
	m.JSON[judgeReq, practice.Attempt]("PUT /api/v1/practice/{id}/verdict", a.judge, write, httpx.Summary("Say how an attempt went: right, part or wrong"))
	m.JSON[oneReq, httpx.None]("DELETE /api/v1/practice/{id}", a.delete, write, httpx.Summary("Delete an attempt"))
}

type listReq struct {
	Exercise string `query:"exercise" json:"-"`
	Which    string `query:"which" json:"-"`
	Before   id.ID  `query:"before" json:"-"`
}

type oneReq struct {
	ID id.ID `path:"id" json:"-"`
}

type doReq struct {
	Exercise ref.Ref `json:"exercise"`
	practice.Step
}

type judgeReq struct {
	oneReq
	Verdict practice.Verdict `json:"verdict"`
}

func (a *API) list(ctx context.Context, r listReq) (out httpx.List[practice.Attempt], err error) {
	v := access.From(ctx)
	if r.Exercise != "" {
		x, err := ref.Parse(r.Exercise)
		if err != nil {
			return out, errs.New(errs.NotFound, "there is no such exercise")
		}
		out.Items, err = a.s.History(ctx, v, x)
		return out, err
	}
	switch r.Which {
	case "":
		list, err := a.s.Recent(ctx, v, r.Before)
		if list.Next != 0 {
			out.Next = list.Next.String()
		}
		out.Items = list.Attempts
		return out, err
	case "open":
		out.Items, err = a.s.Open(ctx, v)
	case "again":
		out.Items, err = a.s.Again(ctx, v)
	default:
		err = errs.Field("which", "the parameter which is open or again")
	}
	return out, err
}

func (a *API) do(ctx context.Context, r doReq) (practice.Attempt, error) {
	return a.s.Do(ctx, access.From(ctx), r.Exercise, r.Step)
}

func (a *API) get(ctx context.Context, r oneReq) (practice.Attempt, error) {
	return a.s.Get(ctx, access.From(ctx), r.ID)
}

func (a *API) judge(ctx context.Context, r judgeReq) (practice.Attempt, error) {
	return a.s.Judge(ctx, access.From(ctx), r.ID, r.Verdict)
}

func (a *API) delete(ctx context.Context, r oneReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

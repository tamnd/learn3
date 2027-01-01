// Package meetapi has the JSON routes of the meetings of groups.
package meetapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/meet"
)

// The scopes of the routes for API tokens.
const (
	Read  = "meetings:read"
	Write = "meetings:write"
)

// API is the feature with the routes.
type API struct{ s *meet.Service }

// New returns the routes for a service.
func New(s *meet.Service) *API { return &API{s} }

// Name returns "meet.api".
func (a *API) Name() string { return "meet.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[listReq, httpx.List[meet.Meeting]]("GET /api/v1/meetings", a.list, read, httpx.Summary("The next meetings in all your groups. With channel, the meetings of one channel, and with past the ones that are over, the last one first"))
	m.JSON[meet.Draft, httpx.List[meet.Meeting]]("POST /api/v1/meetings", a.create, write, httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Make a meeting in a channel with a plan. With weeks, there is one in each week at the same hour of the time zone"))
	m.JSON[oneReq, meet.Meeting]("GET /api/v1/meetings/{id}", a.get, read, httpx.Summary("One meeting"))
	m.JSON[changeReq, meet.Meeting]("PATCH /api/v1/meetings/{id}", a.change, write, httpx.Summary("Change a meeting. Version is the one that you read, and a field that is not there stays as it is"))
	m.JSON[oneReq, meet.Coming]("GET /api/v1/meetings/{id}/people", a.coming, read, httpx.Summary("The people who said that they come to a meeting. Only the members of the group see them"))
	m.JSON[comeReq, meet.Coming]("PUT /api/v1/meetings/{id}/people", a.come, write, httpx.Summary("Say that you come to a meeting, or take it back"))
	m.JSON[deleteReq, httpx.None]("DELETE /api/v1/meetings/{id}", a.delete, write, httpx.Summary("Delete a meeting. With later, the meetings of its series that come after it go away too"))
}

type oneReq struct {
	ID id.ID `path:"id" json:"-"`
}

type listReq struct {
	Channel id.ID `query:"channel" json:"-"`
	Past    bool  `query:"past" json:"-"`
	Before  id.ID `query:"before" json:"-"` // the field next of the page before
}

type changeReq struct {
	oneReq
	meet.Change
}

type comeReq struct {
	oneReq
	Come bool `json:"come"`
}

type deleteReq struct {
	oneReq
	Later bool `query:"later" json:"-"`
}

func (a *API) list(ctx context.Context, r listReq) (out httpx.List[meet.Meeting], err error) {
	v := access.From(ctx)
	switch {
	case r.Channel == 0:
		out.Items, err = a.s.Mine(ctx, v)
	case r.Past:
		var more bool
		if _, out.Items, more, err = a.s.Past(ctx, v, r.Channel, r.Before); more {
			out.Next = out.Items[len(out.Items)-1].ID.String()
		}
	default:
		_, out.Items, err = a.s.Next(ctx, v, r.Channel)
	}
	return out, err
}

func (a *API) create(ctx context.Context, d meet.Draft) (out httpx.List[meet.Meeting], err error) {
	out.Items, err = a.s.Make(ctx, access.From(ctx), d)
	return out, err
}

func (a *API) get(ctx context.Context, r oneReq) (meet.Meeting, error) {
	m, _, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return m, err
}

func (a *API) change(ctx context.Context, r changeReq) (meet.Meeting, error) {
	return a.s.Change(ctx, access.From(ctx), r.ID, r.Change)
}

func (a *API) delete(ctx context.Context, r deleteReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID, r.Later)
}

func (a *API) coming(ctx context.Context, r oneReq) (meet.Coming, error) {
	return a.s.Coming(ctx, access.From(ctx), r.ID)
}

func (a *API) come(ctx context.Context, r comeReq) (meet.Coming, error) {
	v := access.From(ctx)
	if err := a.s.Come(ctx, v, r.ID, r.Come); err != nil {
		return meet.Coming{}, err
	}
	return a.s.Coming(ctx, v, r.ID)
}

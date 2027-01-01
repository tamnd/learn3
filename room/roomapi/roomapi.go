// Package roomapi has the JSON routes of the study rooms of groups.
package roomapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/room"
)

// The scopes of the routes for API tokens.
const (
	Read  = "rooms:read"
	Write = "rooms:write"
)

// API is the feature with the routes.
type API struct{ s *room.Service }

// New returns the routes for a service.
func New(s *room.Service) *API { return &API{s} }

// Name returns "room.api".
func (a *API) Name() string { return "room.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[groupReq, httpx.List[room.Room]]("GET /api/v1/groups/{id}/study", a.list, read, httpx.Summary("The study room of a group that is open now, and then the last ones. An open room has no end, and it has the people who are there"))
	m.JSON[startReq, room.Room]("POST /api/v1/groups/{id}/study", a.start, write, httpx.Summary("Open a study room in a group. When one is open, the answer has that one. You are in the room after the next request"))
	m.JSON[stayReq, room.Room]("PUT /api/v1/study/{id}/here", a.stay, write, httpx.Summary("Say that you are in a study room, and what you do: read, cards, exercises or notes. Send it again each 40 seconds"))
	m.JSON[roomReq, room.Room]("DELETE /api/v1/study/{id}/here", a.leave, write, httpx.Summary("Leave a study room. The last one who leaves closes it"))
}

type groupReq struct {
	ID id.ID `path:"id" json:"-"`
}

type startReq struct {
	groupReq
	room.Draft
}

type roomReq struct {
	ID id.ID `path:"id" json:"-"`
}

type stayReq struct {
	roomReq
	Doing string `json:"doing"`
}

func (a *API) list(ctx context.Context, r groupReq) (out httpx.List[room.Room], err error) {
	v := access.From(ctx)
	x, open, err := a.s.Open(ctx, v, r.ID)
	if err != nil {
		return out, err
	}
	past, _, err := a.s.Past(ctx, v, r.ID)
	if open {
		out.Items = append(out.Items, x)
	}
	out.Items = append(out.Items, past...)
	return out, err
}

func (a *API) start(ctx context.Context, r startReq) (room.Room, error) {
	return a.s.Start(ctx, access.From(ctx), r.ID, r.Draft)
}

func (a *API) stay(ctx context.Context, r stayReq) (room.Room, error) {
	return a.s.Stay(ctx, access.From(ctx), r.ID, r.Doing)
}

func (a *API) leave(ctx context.Context, r roomReq) (room.Room, error) {
	return a.s.Leave(ctx, access.From(ctx), r.ID)
}

// Package rhythmapi has the JSON routes of the days with work.
package rhythmapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/rhythm"
)

// The scopes of the routes for API tokens.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *rhythm.Service }

// New returns the routes for a service.
func New(s *rhythm.Service) *API { return &API{s} }

// Name returns "rhythm.api".
func (a *API) Name() string { return "rhythm.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	write := httpx.Scope(Write)
	m.JSON[httpx.None, rhythm.State]("GET /api/v1/rhythm", a.get, httpx.Scope(Read), httpx.Summary("The days on which you worked, the goal of the week and the pauses"))
	m.JSON[wish, rhythm.State]("PUT /api/v1/rhythm", a.goal, write, httpx.Summary("Choose on how many days in a week you want to work, from 2 to 7"))
	m.JSON[rest, rhythm.State]("POST /api/v1/rhythm/pauses", a.pause, write, httpx.Summary("Make a pause for some weeks. It does not break the weeks in a row"))
	m.JSON[one, rhythm.State]("DELETE /api/v1/rhythm/pauses/{day}", a.resume, write, httpx.Summary("Take back the pause that has the week of this day"))
}

type wish struct {
	Goal int `json:"goal"`
}

type rest struct {
	From  day.Day `json:"from"`
	Weeks int     `json:"weeks"`
}

type one struct {
	Day day.Day `path:"day" json:"-"`
}

func (a *API) get(ctx context.Context, _ httpx.None) (rhythm.State, error) {
	return a.s.Get(ctx, access.From(ctx))
}

func (a *API) goal(ctx context.Context, r wish) (rhythm.State, error) {
	return a.s.SetGoal(ctx, access.From(ctx), r.Goal)
}

func (a *API) pause(ctx context.Context, r rest) (rhythm.State, error) {
	return a.s.Pause(ctx, access.From(ctx), r.From, r.Weeks)
}

func (a *API) resume(ctx context.Context, r one) (rhythm.State, error) {
	return a.s.Resume(ctx, access.From(ctx), r.Day)
}

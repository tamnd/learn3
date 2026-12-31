// Package reviewapi has the JSON routes of the cards.
package reviewapi

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
)

// The scopes of the routes for API tokens. All features about the study of a person share them.
const (
	Read  = "study:read"
	Write = "study:write"
)

// API is the feature with the routes.
type API struct{ s *review.Service }

// New returns the routes for a service.
func New(s *review.Service) *API { return &API{s} }

// Name returns "review.api".
func (a *API) Name() string { return "review.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[planReq, plan]("GET /api/v1/review", a.plan, httpx.Member(), read, httpx.Summary("The cards for now, in their order, each with its two sides. With more=true: the cards after the time of the day is over"))
	m.JSON[answersReq, httpx.List[review.Card]]("POST /api/v1/review/answers", a.answers, write, httpx.Summary("Send the answers to cards. Each one has the number of answers (reps) that the card had, so an answer that comes twice counts once"))
	m.JSON[httpx.None, review.Card]("POST /api/v1/review/undo", a.undo, write, httpx.Summary("Take back your last answer"))
	m.JSON[listReq, httpx.List[card]]("GET /api/v1/review/cards", a.list, httpx.Member(), read, httpx.Summary("All your cards, the newest first"))
	m.JSON[addReq, added]("POST /api/v1/review/cards", a.add, write, httpx.Summary("Make cards from concepts, theorems and checks. A thing that has a card keeps it"))
	m.JSON[cardReq, httpx.None]("DELETE /api/v1/review/cards/{id}", a.remove, write, httpx.Summary("Remove a card and its answers"))
	m.JSON[httpx.None, review.Settings]("GET /api/v1/review/settings", a.settings, httpx.Member(), read, httpx.Summary("The minutes for a day, and your time zone"))
	m.JSON[review.Change, review.Settings]("PUT /api/v1/review/settings", a.set, write, httpx.Summary("Change the minutes for a day, or your time zone"))
}

type planReq struct {
	More string `query:"more" json:"-"`
}

type listReq struct {
	Before string `query:"before" json:"-"`
}

type cardReq struct {
	ID id.ID `path:"id" json:"-"`
}

type addReq struct {
	Sources []ref.Ref `json:"sources"`
}

type added struct {
	Added int `json:"added"`
}

type answersReq struct {
	Answers []review.Answer `json:"answers"`
}

type card struct {
	review.Card
	Face review.Face `json:"face"`
}

type plan struct {
	Items   []card    `json:"items"`
	Minutes int       `json:"minutes"`       // that they take, about
	Rest    int       `json:"rest"`          // the cards that wait
	Next    time.Time `json:"next,omitzero"` // when the next card comes back that is not here
	Undo    bool      `json:"undo"`          // there is an answer that you can take back
	Done    int       `json:"done"`          // the cards with an answer of today that are not here
	Right   int       `json:"right"`         // the cards of done that you knew each time
}

// faces adds the two sides. A card whose source went away in this moment is absent.
func (a *API) faces(ctx context.Context, cards []review.Card) ([]card, error) {
	faces, err := a.s.Faces(ctx, access.From(ctx), doc.View{}, cards...)
	out := make([]card, 0, len(cards))
	for _, c := range cards {
		if f, ok := faces[c.ID]; ok {
			out = append(out, card{c, f})
		}
	}
	return out, err
}

func (a *API) plan(ctx context.Context, r planReq) (plan, error) {
	var more time.Time
	if r.More == "true" {
		more = time.Now()
	}
	p, err := a.s.Plan(ctx, access.From(ctx), more)
	if err != nil {
		return plan{}, err
	}
	items, err := a.faces(ctx, p.Cards)
	return plan{items, p.Minutes, p.Rest, p.Next, p.Undo, p.Done, p.Right}, err
}

func (a *API) answers(ctx context.Context, r answersReq) (out httpx.List[review.Card], err error) {
	out.Items, err = a.s.Answer(ctx, access.From(ctx), r.Answers...)
	return out, err
}

func (a *API) undo(ctx context.Context, _ httpx.None) (review.Card, error) {
	return a.s.Undo(ctx, access.From(ctx))
}

func (a *API) list(ctx context.Context, r listReq) (out httpx.List[card], err error) {
	var before id.ID
	if r.Before != "" {
		if before, err = id.Parse(r.Before); err != nil {
			return out, errs.Field("before", "this is not an id")
		}
	}
	list, err := a.s.List(ctx, access.From(ctx), before)
	if err != nil {
		return out, err
	}
	if list.Next != 0 {
		out.Next = list.Next.String()
	}
	out.Items, err = a.faces(ctx, list.Cards)
	return out, err
}

func (a *API) add(ctx context.Context, r addReq) (added, error) {
	n, err := a.s.Add(ctx, access.From(ctx), r.Sources...)
	return added{n}, err
}

func (a *API) remove(ctx context.Context, r cardReq) (httpx.None, error) {
	return httpx.None{}, a.s.Remove(ctx, access.From(ctx), r.ID)
}

func (a *API) settings(ctx context.Context, _ httpx.None) (review.Settings, error) {
	return a.s.Settings(ctx, access.From(ctx))
}

func (a *API) set(ctx context.Context, c review.Change) (review.Settings, error) {
	return a.s.Set(ctx, access.From(ctx), c)
}

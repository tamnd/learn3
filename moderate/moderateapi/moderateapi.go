// Package moderateapi has the JSON routes for reports, and for what moderators did about a person. The work of the moderators has only pages, because a token does not have their right.
package moderateapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/moderate"
)

// The scopes of the routes for API tokens.
const (
	Read  = "reports:read"
	Write = "reports:write"
)

// API is the feature with the routes.
type API struct{ s *moderate.Service }

// New returns the routes for a service.
func New(s *moderate.Service) *API { return &API{s} }

// Name returns "moderate.api".
func (a *API) Name() string { return "moderate.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[moderate.Report, httpx.None]("POST /api/v1/reports", a.report, write, httpx.Summary("Report a thing or a person to the moderators. The reason is spam, attack, adult, answers or other"))
	m.JSON[httpx.None, httpx.List[moderate.Sent]]("GET /api/v1/reports", a.sent, httpx.Member(), read, httpx.Summary("Your last reports and what became of them"))
	m.JSON[httpx.None, httpx.List[moderate.Told]]("GET /api/v1/moderation/actions", a.told, httpx.Member(), read, httpx.Summary("What moderators did about you"))
	m.JSON[appealReq, httpx.None]("POST /api/v1/moderation/actions/{id}/appeal", a.appeal, write, httpx.Summary("Ask for another look at an action about you, one time"))
	m.JSON[httpx.None, httpx.List[moderate.Quarter]]("GET /api/v1/moderation/totals", a.totals, read, httpx.Summary("The numbers of reports and actions in each quarter"))
}

type appealReq struct {
	ID   id.ID  `path:"id" json:"-"`
	Text string `json:"text"`
}

func (a *API) report(ctx context.Context, r moderate.Report) (httpx.None, error) {
	return httpx.None{}, a.s.Report(ctx, access.From(ctx), r)
}

func (a *API) sent(ctx context.Context, _ httpx.None) (out httpx.List[moderate.Sent], err error) {
	out.Items, err = a.s.Sent(ctx, access.From(ctx))
	return out, err
}

func (a *API) told(ctx context.Context, _ httpx.None) (out httpx.List[moderate.Told], err error) {
	out.Items, err = a.s.Told(ctx, access.From(ctx))
	return out, err
}

func (a *API) appeal(ctx context.Context, r appealReq) (httpx.None, error) {
	return httpx.None{}, a.s.Appeal(ctx, access.From(ctx), r.ID, r.Text)
}

func (a *API) totals(ctx context.Context, _ httpx.None) (out httpx.List[moderate.Quarter], err error) {
	out.Items, err = a.s.Totals(ctx)
	return out, err
}

// Package notifyapi has the JSON routes of the notifications.
package notifyapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/notify"
)

// The scopes of the routes for API tokens.
const (
	Read  = "notify:read"
	Write = "notify:write"
)

// API is the feature with the routes.
type API struct{ s *notify.Service }

// New returns the routes for a service.
func New(s *notify.Service) *API { return &API{s} }

// Name returns "notify.api".
func (a *API) Name() string { return "notify.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[listReq, page]("GET /api/v1/notifications", a.list, httpx.Member(), read, httpx.Summary("Your notifications, the newest first. Lines about the same thing are one line. Reading them does not mark them as seen"))
	m.JSON[seenReq, httpx.None]("POST /api/v1/notifications/seen", a.seen, write, httpx.Summary("Mark all notifications up to one of them as seen. Such a notification is in no letter"))
	m.JSON[httpx.None, notify.Settings]("GET /api/v1/notifications/settings", a.settings, httpx.Member(), read, httpx.Summary("What you want to hear of, and the time for letters"))
	m.JSON[notify.Change, notify.Settings]("PUT /api/v1/notifications/settings", a.set, write, httpx.Summary("Change some of the settings. A setting that is absent stays as it is. A topic is replaced as a whole"))
	m.JSON[httpx.None, httpx.List[notify.Device]]("GET /api/v1/notifications/devices", a.devices, httpx.Member(), read, httpx.Summary("The browsers that get push messages for you. Only a browser can add itself, on the page of the settings"))
	m.JSON[deviceReq, httpx.None]("DELETE /api/v1/notifications/devices/{id}", a.remove, write, httpx.Summary("Send no more push messages to a browser"))
}

type listReq struct {
	Before string `query:"before" json:"-"`
}

type page struct {
	Items []notify.Item `json:"items"`
	Next  string        `json:"next,omitzero"`
	Until id.ID         `json:"until,omitzero"` // the newest line. Send it to mark the lines as seen
	New   int           `json:"new"`            // how many notifications are new, on all pages
}

func (a *API) list(ctx context.Context, r listReq) (out page, err error) {
	var before id.ID
	if r.Before != "" {
		if before, err = id.Parse(r.Before); err != nil {
			return out, errs.Field("before", "this is not an id")
		}
	}
	v := access.From(ctx)
	p, err := a.s.List(ctx, v, before)
	if err != nil {
		return out, err
	}
	out.Items, out.Until = p.Items, p.Until
	if p.Next != 0 {
		out.Next = p.Next.String()
	}
	out.New, err = a.s.Count(ctx, v)
	return out, err
}

type seenReq struct {
	Until id.ID `json:"until"`
}

func (a *API) seen(ctx context.Context, r seenReq) (httpx.None, error) {
	return httpx.None{}, a.s.Seen(ctx, access.From(ctx), r.Until)
}

func (a *API) settings(ctx context.Context, _ httpx.None) (notify.Settings, error) {
	return a.s.Settings(ctx, access.From(ctx))
}

func (a *API) set(ctx context.Context, c notify.Change) (notify.Settings, error) {
	return a.s.Set(ctx, access.From(ctx), c)
}

func (a *API) devices(ctx context.Context, _ httpx.None) (out httpx.List[notify.Device], err error) {
	out.Items, err = a.s.Devices(ctx, access.From(ctx))
	return out, err
}

type deviceReq struct {
	ID id.ID `path:"id" json:"-"`
}

func (a *API) remove(ctx context.Context, r deviceReq) (httpx.None, error) {
	return httpx.None{}, a.s.RemoveDevice(ctx, access.From(ctx), r.ID)
}

// Package blobapi has the routes to add a picture and to look at it before it is in a text.
package blobapi

import (
	"context"
	"io"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// Write is the scope of the route for API tokens.
const Write = "pictures:write"

// API is the feature with the routes.
type API struct{ p *blob.Pictures }

// New returns the feature.
func New(p *blob.Pictures) *API { return &API{p} }

// Name returns "blob.api".
func (a *API) Name() string { return "blob.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	m.JSON[addReq, blob.Picture]("POST /api/v1/pictures", a.add, httpx.Scope(Write), httpx.Cost(3), httpx.MaxBody(blob.MaxPicture+1), httpx.Status(http.StatusCreated),
		httpx.Summary("Add a picture. Then name its id in the text that it belongs to. Without a text it goes away after a day"))
	m.Page("GET /api/v1/pictures/{id}", a.waiting, httpx.Scope(Write), httpx.Cost(0), httpx.Member())
}

type addReq struct {
	Body io.Reader `body:"image/*" json:"-"`
}

func (a *API) add(ctx context.Context, r addReq) (blob.Picture, error) {
	return a.p.Add(ctx, access.From(ctx), r.Body)
}

// waiting shows a picture to the person who added it, until it is in a text.
func (a *API) waiting(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.Wrap(errs.NotFound, err, "this picture does not exist, or you cannot see it")
	}
	if _, err := a.p.Waiting(r.Context(), access.From(r.Context()), x); err != nil {
		return err
	}
	c, err := a.p.Open(r.Context(), x, r.URL.Query().Has("large"))
	if err != nil {
		return err
	}
	defer c.Close()
	return httpx.File(w, r, c, c.Kind, c.Tag)
}

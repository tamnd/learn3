// Package shelfapi has the JSON routes of the shelves of groups.
package shelfapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/shelf"
)

// The scopes of the routes for API tokens.
const (
	Read  = "shelf:read"
	Write = "shelf:write"
)

// Options connects the routes with other features.
type Options struct {
	// Word returns the words for the kinds of blocks in a language, as ui.UI.WordIn does.
	Word func(lang string) func(kind string) string

	// Opened says which exercises the viewer finished. A hidden text with the solution of such an exercise is open.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)
}

// API is the feature with the routes.
type API struct {
	s   *shelf.Service
	opt Options
}

// New returns the routes for a service.
func New(s *shelf.Service, opt Options) *API { return &API{s, opt} }

// Name returns "shelf.api".
func (a *API) Name() string { return "shelf.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	member, read, write := httpx.Member(), httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[httpx.None, httpx.List[shelf.Shelf]]("GET /api/v1/shelf", a.open, member, read, httpx.Summary("The shelves in your groups where you can put something"))
	m.JSON[listReq, httpx.List[shelf.Entry]]("GET /api/v1/shelf/{id}", a.list, read, httpx.Summary("The notes and the articles on the shelf of a channel, the newest first"))
	m.JSON[putReq, shelf.Entry]("POST /api/v1/shelf/{id}", a.put, write, httpx.Summary("Put a note of your own or a public article on the shelf. Thing is a reference, as note:… or article:…. The people who can read the channel see the note as it is now, and as you change it later"))
	m.JSON[oneReq, entry]("GET /api/v1/shelved/{id}", a.get, read, httpx.Summary("One thing on a shelf. A note has its text as HTML, and an article has its own route"))
	m.JSON[oneReq, httpx.None]("DELETE /api/v1/shelved/{id}", a.take, write, httpx.Summary("Take a thing off the shelf. The note or the article stays as it is"))
}

type oneReq struct {
	ID id.ID `path:"id" json:"-"`
}

type listReq struct {
	oneReq
	Before id.ID `query:"before" json:"-"` // the field next of the page before
}

type putReq struct {
	oneReq
	Thing ref.Ref `json:"thing"`
}

type entry struct {
	shelf.Entry
	Text *shelf.Text `json:"text,omitzero"`
}

func (a *API) open(ctx context.Context, _ httpx.None) (out httpx.List[shelf.Shelf], err error) {
	out.Items, err = a.s.Open(ctx, access.From(ctx))
	return out, err
}

func (a *API) list(ctx context.Context, r listReq) (out httpx.List[shelf.Entry], err error) {
	p, err := a.s.List(ctx, access.From(ctx), r.ID, r.Before)
	out.Items = p.Entries
	if p.Next != 0 {
		out.Next = p.Next.String()
	}
	return out, err
}

func (a *API) put(ctx context.Context, r putReq) (shelf.Entry, error) {
	return a.s.Put(ctx, access.From(ctx), r.ID, r.Thing)
}

func (a *API) get(ctx context.Context, r oneReq) (entry, error) {
	v := access.From(ctx)
	e, _, err := a.s.Get(ctx, v, r.ID)
	if err != nil || e.Thing.Kind != ref.Note {
		return entry{Entry: e}, err
	}
	view := doc.View{Opened: a.opt.Opened}
	if a.opt.Word != nil {
		view.Word = a.opt.Word(v.Lang)
	}
	e, _, text, err := a.s.Read(ctx, v, view, r.ID)
	return entry{e, &text}, err
}

func (a *API) take(ctx context.Context, r oneReq) (httpx.None, error) {
	return httpx.None{}, a.s.Take(ctx, access.From(ctx), r.ID)
}

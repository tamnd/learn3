// Package directapi has the JSON routes of the conversations between people. The messages have the routes of the chat, with the id of the conversation as the id of the channel.
package directapi

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// The scopes of the routes for API tokens. A token without them does not see the messages of conversations in the routes of the chat.
const (
	Read  = "direct:read"
	Write = "direct:write"
)

// Find returns the person with a handle, as account.Service.Find does.
type Find func(ctx context.Context, handle string) (id.ID, error)

// API is the feature with the routes.
type API struct {
	s    *direct.Service
	find Find
}

// New returns the routes for a service.
func New(s *direct.Service, find Find) *API { return &API{s, find} }

// Name returns "direct.api".
func (a *API) Name() string { return "direct.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	member, read, write := httpx.Member(), httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[pageReq, httpx.List[direct.Conversation]]("GET /api/v1/direct", a.list(a.s.List), member, read, httpx.Summary("Your conversations, the one with the newest message first"))
	m.JSON[startReq, direct.Conversation]("POST /api/v1/direct", a.start, write, httpx.Summary("Open the conversation with the people whose handles are in to. It is made when it is not there. Then write with POST /api/v1/chat/{id}/messages. Before somebody accepts, you can write one message"))
	m.JSON[pageReq, httpx.List[direct.Conversation]]("GET /api/v1/direct/requests", a.list(a.s.Requests), member, read, httpx.Summary("The conversations that wait until you accept or refuse them"))
	m.JSON[httpx.None, direct.Counts]("GET /api/v1/direct/unread", a.unread, member, read, httpx.Summary("The number of conversations with new messages, and of requests. They stop at 100"))
	m.JSON[httpx.None, settings]("GET /api/v1/direct/settings", a.settings, member, read, httpx.Summary("Who can write to you without a request"))
	m.JSON[settings, settings]("PUT /api/v1/direct/settings", a.set, write, httpx.Summary("Choose who can write to you without a request: followed for the people whom you follow, together for the people in your groups too, or anybody"))
	m.JSON[oneReq, direct.Conversation]("GET /api/v1/direct/{id}", a.get, member, read, httpx.Summary("One conversation with its people"))
	m.JSON[oneReq, httpx.None]("POST /api/v1/direct/{id}/accept", a.change(a.s.Accept), write, httpx.Summary("Accept a request"))
	m.JSON[oneReq, httpx.None]("POST /api/v1/direct/{id}/refuse", a.change(a.s.Refuse), write, httpx.Summary("Refuse a request. The sender does not hear of it"))
	m.JSON[oneReq, httpx.None]("POST /api/v1/direct/{id}/leave", a.change(a.s.Leave), write, httpx.Summary("Leave a conversation of several people for ever. A conversation of two people is only deleted for you"))
}

type pageReq struct {
	Before id.ID `query:"before" json:"-"` // the field next of the page before
}

type oneReq struct {
	ID id.ID `path:"id" json:"-"`
}

type startReq struct {
	To []string `json:"to"`
}

type settings struct {
	Who direct.Who `json:"who"`
}

func (a *API) list(from func(context.Context, access.Viewer, id.ID) (direct.Page, error)) func(context.Context, pageReq) (httpx.List[direct.Conversation], error) {
	return func(ctx context.Context, r pageReq) (out httpx.List[direct.Conversation], err error) {
		p, err := from(ctx, access.From(ctx), r.Before)
		out.Items = p.Conversations
		if p.Next != 0 {
			out.Next = p.Next.String()
		}
		return out, err
	}
}

func (a *API) start(ctx context.Context, r startReq) (direct.Conversation, error) {
	var people []id.ID
	for _, h := range r.To[:min(len(r.To), 2*direct.MaxPeople)] {
		p, err := a.find(ctx, h)
		if err != nil {
			return direct.Conversation{}, err
		}
		people = append(people, p)
	}
	return a.s.Start(ctx, access.From(ctx), people)
}

func (a *API) unread(ctx context.Context, _ httpx.None) (direct.Counts, error) {
	return a.s.Count(ctx, access.From(ctx))
}

func (a *API) settings(ctx context.Context, _ httpx.None) (settings, error) {
	who, err := a.s.Rule(ctx, access.From(ctx))
	return settings{who}, err
}

func (a *API) set(ctx context.Context, x settings) (settings, error) {
	return x, a.s.SetRule(ctx, access.From(ctx), x.Who)
}

func (a *API) get(ctx context.Context, r oneReq) (direct.Conversation, error) {
	return a.s.Get(ctx, access.From(ctx), r.ID)
}

func (a *API) change(do func(context.Context, access.Viewer, id.ID) error) func(context.Context, oneReq) (httpx.None, error) {
	return func(ctx context.Context, r oneReq) (httpx.None, error) {
		return httpx.None{}, do(ctx, access.From(ctx), r.ID)
	}
}

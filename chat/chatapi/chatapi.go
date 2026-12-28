// Package chatapi has the JSON routes of the messages in channels.
package chatapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// The scopes of the routes for API tokens.
const (
	Read  = "chat:read"
	Write = "chat:write"
)

// maxAsked is the number of channels in one question for the unread messages.
const maxAsked = 50

// API is the feature with the routes.
type API struct{ s *chat.Service }

// New returns the routes for a service.
func New(s *chat.Service) *API { return &API{s} }

// Name returns "chat.api".
func (a *API) Name() string { return "chat.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[unreadReq, httpx.List[Unread]]("GET /api/v1/chat/unread", a.unread, read, httpx.Summary("The channels in the parameter channel that have messages which you did not read, with their number. 100 means more than 99"))
	m.JSON[topicsReq, httpx.List[chat.Topic]]("GET /api/v1/chat/{id}/topics", a.topics, read, httpx.Summary("The topics of a channel, the one with the newest message first"))
	m.JSON[pageReq, Page]("GET /api/v1/chat/{id}/messages", a.all, read, httpx.Summary("The newest messages of a channel from all topics, the oldest one of them first. With before or after, the messages before or after one of them. With at, the messages around it"))
	m.JSON[sendReq, chat.Message]("POST /api/v1/chat/{id}/messages", a.send, write, httpx.Status(http.StatusCreated), httpx.Summary("Write a message. It goes to the topic with an id, with a name, or about a thing of the library, as exercise:math/exr:rank. Without them, it goes to the topic of the day. When you send the same nonce again, you get the message that is already there"))
	m.JSON[spaceReq, httpx.None]("POST /api/v1/chat/{id}/read", a.readAll, write, httpx.Summary("Say that you read all messages of a channel"))
	m.JSON[spaceReq, chat.Topic]("GET /api/v1/topics/{id}", a.topic, read, httpx.Summary("One topic, without its messages"))
	m.JSON[pageReq, Page]("GET /api/v1/topics/{id}/messages", a.messages, read, httpx.Summary("The messages of one topic, as the ones of a channel"))
	m.JSON[readReq, httpx.None]("POST /api/v1/topics/{id}/read", a.read, write, httpx.Summary("Say that you read a topic up to a message. It never goes back"))
	m.JSON[spaceReq, chat.Message]("GET /api/v1/messages/{id}", a.get, read, httpx.Summary("One message"))
}

// Page is a part of the messages, the oldest one first.
type Page struct {
	Items []chat.Message `json:"items"`
	Older id.ID          `json:"older,omitzero"` // the parameter before for the messages before these
	Newer id.ID          `json:"newer,omitzero"` // the parameter after for the messages after these
}

// Unread has the unread messages of one channel.
type Unread struct {
	Channel id.ID `json:"channel"`
	Unread  int   `json:"unread"`
}

type unreadReq struct {
	Channels []string `query:"channel" json:"-"`
}

func (a *API) unread(ctx context.Context, r unreadReq) (l httpx.List[Unread], err error) {
	if len(r.Channels) > maxAsked {
		return l, errs.Field("channel", "ask for at most %d channels", maxAsked)
	}
	ids := make([]id.ID, len(r.Channels))
	for i, c := range r.Channels {
		if ids[i], err = id.Parse(c); err != nil {
			return l, errs.Field("channel", "this is not the id of a channel")
		}
	}
	news, err := a.s.Unread(ctx, access.From(ctx), ids...)
	if err != nil {
		return l, err
	}
	l.Items = []Unread{}
	for _, c := range ids {
		if n := news[c]; n > 0 {
			l.Items = append(l.Items, Unread{c, n})
			delete(news, c)
		}
	}
	return l, nil
}

type spaceReq struct {
	ID id.ID `path:"id" json:"-"`
}

type topicsReq struct {
	spaceReq
	Before id.ID `query:"before" json:"-"`
}

func (a *API) topics(ctx context.Context, r topicsReq) (l httpx.List[chat.Topic], err error) {
	page, err := a.s.Topics(ctx, access.From(ctx), r.ID, r.Before)
	if err != nil {
		return l, err
	}
	l.Items = page.Topics
	if page.Next != 0 {
		l.Next = page.Next.String()
	}
	return l, nil
}

func (a *API) topic(ctx context.Context, r spaceReq) (chat.Topic, error) {
	return a.s.Topic(ctx, access.From(ctx), r.ID)
}

type pageReq struct {
	spaceReq
	Before id.ID `query:"before" json:"-"`
	After  id.ID `query:"after" json:"-"`
	At     id.ID `query:"at" json:"-"`
}

func (r pageReq) in() chat.Range { return chat.Range{Before: r.Before, After: r.After, At: r.At} }

func (a *API) all(ctx context.Context, r pageReq) (Page, error) {
	t, err := a.s.All(ctx, access.From(ctx), r.ID, r.in())
	return a.page(ctx, t, err)
}

func (a *API) messages(ctx context.Context, r pageReq) (Page, error) {
	t, err := a.s.Messages(ctx, access.From(ctx), r.ID, r.in())
	return a.page(ctx, t, err)
}

// page fills the references in the texts for the person who asks.
func (a *API) page(ctx context.Context, t chat.Talk, err error) (Page, error) {
	if err != nil {
		return Page{}, err
	}
	list := make([]*chat.Message, len(t.Messages))
	for i := range t.Messages {
		list[i] = &t.Messages[i]
	}
	return Page{t.Messages, t.Older, t.Newer}, a.s.Finish(ctx, doc.View{}, list...)
}

func (a *API) one(ctx context.Context, m chat.Message, err error) (chat.Message, error) {
	if err != nil {
		return chat.Message{}, err
	}
	return m, a.s.Finish(ctx, doc.View{}, &m)
}

type sendReq struct {
	spaceReq
	chat.Draft
}

func (a *API) send(ctx context.Context, r sendReq) (chat.Message, error) {
	m, err := a.s.Send(ctx, access.From(ctx), r.ID, r.Draft)
	return a.one(ctx, m, err)
}

func (a *API) get(ctx context.Context, r spaceReq) (chat.Message, error) {
	m, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return a.one(ctx, m, err)
}

func (a *API) readAll(ctx context.Context, r spaceReq) (httpx.None, error) {
	return httpx.None{}, a.s.ReadAll(ctx, access.From(ctx), r.ID)
}

type readReq struct {
	spaceReq
	Last id.ID `json:"last"` // the newest message that you read
}

func (a *API) read(ctx context.Context, r readReq) (httpx.None, error) {
	return httpx.None{}, a.s.Read(ctx, access.From(ctx), r.ID, r.Last)
}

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
	m.JSON[spaceReq, Cover]("GET /api/v1/chat/{id}/cover", a.cover, read, httpx.Summary("Whether the site covers the messages of a channel about sections that you did not read"))
	m.JSON[coverReq, Cover]("PUT /api/v1/chat/{id}/cover", a.setCover, write, httpx.Summary("Switch this cover on or off for you"))
	m.JSON[spaceReq, chat.Topic]("GET /api/v1/topics/{id}", a.topic, read, httpx.Summary("One topic, without its messages"))
	m.JSON[pageReq, Page]("GET /api/v1/topics/{id}/messages", a.messages, read, httpx.Summary("The messages of one topic, as the ones of a channel"))
	m.JSON[readReq, httpx.None]("POST /api/v1/topics/{id}/read", a.read, write, httpx.Summary("Say that you read a topic up to a message. It never goes back"))
	m.JSON[spaceReq, chat.Message]("GET /api/v1/messages/{id}", a.get, read, httpx.Summary("One message"))
	m.JSON[editReq, chat.Message]("PATCH /api/v1/messages/{id}", a.edit, write, httpx.Summary("Give your message a new text. Send the version that you changed. When the message has another one now, the answer is 409 and nothing changes"))
	m.JSON[spaceReq, httpx.None]("DELETE /api/v1/messages/{id}", a.delete, write, httpx.Summary("Delete your message and its history, or the one of another person when you have the right for it"))
	m.JSON[spaceReq, httpx.List[chat.Version]]("GET /api/v1/messages/{id}/versions", a.versions, read, httpx.Summary("All texts that a message had, the oldest first"))
	m.JSON[moveReq, chat.Message]("POST /api/v1/messages/{id}/move", a.move, write, httpx.Summary("Move a message to the topic with an id, with a name, or about a thing of the library. With what as later, all messages after it go too, and with all, the whole topic goes. When no topic has the name, the whole topic only gets a new name"))
	m.JSON[spaceReq, chat.Topic]("PUT /api/v1/topics/{id}/done", a.settle(true), write, httpx.Summary("Mark a topic as done"))
	m.JSON[spaceReq, chat.Topic]("DELETE /api/v1/topics/{id}/done", a.settle(false), write, httpx.Summary("Open a topic again that was done"))
	m.JSON[spaceReq, httpx.List[chat.Hook]]("GET /api/v1/chat/{id}/hooks", a.hooks, read, httpx.Summary("The webhooks of a channel, for a person who can manage the channel"))
	m.JSON[hookReq, Hook]("POST /api/v1/chat/{id}/hooks", a.newHook, write, httpx.Status(http.StatusCreated), httpx.Summary("Make a webhook. The answer has the path of its secret address, which you cannot see again"))
	m.JSON[spaceReq, httpx.None]("DELETE /api/v1/hooks/{id}", a.deleteHook, write, httpx.Summary("Delete a webhook. Its address stops at once, and its messages stay"))
	m.JSON[postReq, chat.Posted]("POST "+HookPath+"{secret}", a.post, httpx.Open(), httpx.Status(http.StatusCreated), httpx.Summary("Write a message to a channel with the secret address of a webhook. It needs no account and no token. The topic is a name, and without it the message goes to the topic of the day"))
}

// Cover says how a channel shows messages about sections that the viewer did not read. Their text is in the answers of the other routes in both cases, and the field covered is for the program that shows it.
type Cover struct {
	Cover bool `json:"cover"`
}

type coverReq struct {
	spaceReq
	Cover bool `json:"cover"`
}

func (a *API) cover(ctx context.Context, r spaceReq) (c Cover, err error) {
	c.Cover, err = a.s.Covers(ctx, access.From(ctx), r.ID)
	return c, err
}

func (a *API) setCover(ctx context.Context, r coverReq) (Cover, error) {
	if err := a.s.Cover(ctx, access.From(ctx), r.ID, r.Cover); err != nil {
		return Cover{}, err
	}
	return a.cover(ctx, r.spaceReq)
}

// HookPath is the beginning of the address of a webhook. The secret comes after it.
const HookPath = "/api/v1/hooks/"

// Hook is a new webhook.
type Hook struct {
	chat.Hook
	Path string `json:"path"` // the secret address, without the one of the site
}

func (a *API) hooks(ctx context.Context, r spaceReq) (l httpx.List[chat.Hook], err error) {
	l.Items, err = a.s.Hooks(ctx, access.From(ctx), r.ID)
	return l, err
}

type hookReq struct {
	spaceReq
	Name string `json:"name"`
}

func (a *API) newHook(ctx context.Context, r hookReq) (Hook, error) {
	h, secret, err := a.s.NewHook(ctx, access.From(ctx), r.ID, r.Name)
	return Hook{h, HookPath + secret}, err
}

func (a *API) deleteHook(ctx context.Context, r spaceReq) (httpx.None, error) {
	return httpx.None{}, a.s.DeleteHook(ctx, access.From(ctx), r.ID)
}

type postReq struct {
	Secret string `path:"secret" json:"-"`
	chat.Post
}

func (a *API) post(ctx context.Context, r postReq) (chat.Posted, error) {
	return a.s.ByHook(ctx, r.Secret, r.Post)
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

type editReq struct {
	spaceReq
	chat.Edit
}

func (a *API) edit(ctx context.Context, r editReq) (chat.Message, error) {
	m, err := a.s.Edit(ctx, access.From(ctx), r.ID, r.Edit)
	return a.one(ctx, m, err)
}

func (a *API) delete(ctx context.Context, r spaceReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) versions(ctx context.Context, r spaceReq) (l httpx.List[chat.Version], err error) {
	if l.Items, err = a.s.Versions(ctx, access.From(ctx), r.ID); err != nil {
		return l, err
	}
	return l, a.s.FinishVersions(ctx, doc.View{}, l.Items)
}

type moveReq struct {
	spaceReq
	chat.Move
}

func (a *API) move(ctx context.Context, r moveReq) (chat.Message, error) {
	m, err := a.s.Move(ctx, access.From(ctx), r.ID, r.Move)
	return a.one(ctx, m, err)
}

func (a *API) settle(done bool) func(context.Context, spaceReq) (chat.Topic, error) {
	return func(ctx context.Context, r spaceReq) (chat.Topic, error) {
		return a.s.Settle(ctx, access.From(ctx), r.ID, done)
	}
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

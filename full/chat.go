package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/direct/directapi"
	"github.com/tamnd/learn3/direct/directweb"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// talks is the kind of a channel with messages, and the rights that have an effect there.
var talks = group.Kind{Name: "chat", Rights: group.View | group.History | group.Write | group.StartTopic | group.MoveTopics | group.Resolve | group.DeleteOthers}

// venue shows a channel of a group, or a conversation between some people, to the chat. A site can have one of the two only.
func venue(groups *group.Service, letters *direct.Service) func(context.Context, access.Viewer, id.ID) (chat.Place, error) {
	return func(ctx context.Context, v access.Viewer, space id.ID) (chat.Place, error) {
		if groups != nil {
			if p, err := channel(ctx, groups, v, space); err != nil || p.ID != 0 {
				return p, err
			}
		}
		if letters != nil {
			return private(ctx, letters, v, space)
		}
		return chat.Place{}, nil // nobody can read there, and the chat has the words for it
	}
}

// private shows a conversation to the chat. A program with a token needs the scopes of the conversations for it, and the ones of the chat are not enough.
func private(ctx context.Context, letters *direct.Service, v access.Viewer, space id.ID) (chat.Place, error) {
	if !v.Allows(directapi.Read) && !v.Allows(directapi.Write) {
		return chat.Place{}, nil
	}
	c, err := letters.Get(ctx, v, space)
	if errs.KindOf(err) == errs.NotFound || c.Request {
		return chat.Place{}, nil // a request has its words in the list of the requests
	}
	if err != nil {
		return chat.Place{}, err
	}
	p := chat.Place{
		ID:       c.ID,
		Name:     c.Name(),
		Audience: access.In(c.ID),
		Rights:   chat.Rights{Read: v.Allows(directapi.Read), Write: c.Write && v.Allows(directapi.Write)},
		Since:    c.Since,
		People:   []access.Person{{ID: v.User}},
		Waiting:  c.Waiting,
	}
	for _, x := range c.People {
		if x.In {
			p.People = append(p.People, x.Person)
		}
	}
	return p, nil
}

// channel shows a channel of a group to the chat.
func channel(ctx context.Context, groups *group.Service, v access.Viewer, space id.ID) (chat.Place, error) {
	c, err := groups.Channel(ctx, v, space)
	if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != talks.Name {
		return chat.Place{}, nil
	}
	if err != nil {
		return chat.Place{}, err
	}
	return chat.Place{
		ID:       c.ID,
		Name:     c.Name,
		About:    c.About,
		Audience: c.Audience(),
		Rights: chat.Rights{
			Read:    c.Rights.Has(group.View),
			History: c.Rights.Has(group.History),
			Write:   c.Rights.Has(group.Write),
			Start:   c.Rights.Has(group.StartTopic),
			Move:    c.Rights.Has(group.MoveTopics),
			Resolve: c.Rights.Has(group.Resolve),
			Delete:  c.Rights.Has(group.DeleteOthers),
			Hooks:   c.Rights.Has(group.ManageChannels),
		},
		Since: c.Since,
		Crowd: c.Members,
	}, nil
}

// above returns the group of a channel, for the link on the pages of the chat. A conversation has the page with all of them there.
func above(groups *group.Service) func(context.Context, access.Viewer, chat.Place) (ref.Card, error) {
	return func(ctx context.Context, v access.Viewer, p chat.Place) (ref.Card, error) {
		if p.Direct() {
			return ref.Card{URL: directweb.Page}, nil
		}
		return groupOf(ctx, groups, v, p.ID)
	}
}

// aside returns the page about a channel or a conversation.
func aside(p chat.Place) string {
	if p.Direct() {
		return direct.URL(p.ID) + "/about"
	}
	return groupweb.AboutChannel(p.ID)
}

// hooks returns the page with the webhooks of a channel. Only a chat has them.
func hooks(c group.Channel) string {
	if c.Kind != talks.Name {
		return ""
	}
	return chatweb.HooksURL(c.ID)
}

// reported returns the cards for the reports to the moderators. The message of a request has no card, because its page does not open before the person accepts it. They can still report it.
func reported(cards ref.Lookup, letters *direct.Service) ref.Lookup {
	if letters == nil {
		return cards
	}
	return func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
		out, err := cards(ctx, refs)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			x, ok := r.ID()
			if _, seen := out[r]; seen || !ok || r.Kind != ref.Message {
				continue
			}
			asks, err := letters.Asks(ctx, access.From(ctx), x)
			if err != nil {
				return nil, err
			}
			if asks {
				out[r] = ref.Card{Ref: r, URL: directweb.Page + "/requests"}
			}
		}
		return out, nil
	}
}

// words gives the beginnings of messages to the list of the conversations.
func words(talk *chat.Service) func(context.Context, access.Viewer, int, []id.ID) (map[id.ID]direct.Text, error) {
	return func(ctx context.Context, v access.Viewer, n int, messages []id.ID) (map[id.ID]direct.Text, error) {
		list, err := talk.Shorts(ctx, v, n, messages...)
		out := make(map[id.ID]direct.Text, len(list))
		for x, m := range list {
			out[x] = direct.Text{Author: m.Author, Text: m.Text, At: m.At}
		}
		return out, err
	}
}

// doors returns the pages of the channels in a list, with the messages that the viewer did not read.
func doors(talk *chat.Service) func(context.Context, access.Viewer, []group.Channel) (map[id.ID]groupweb.Place, error) {
	return func(ctx context.Context, v access.Viewer, list []group.Channel) (map[id.ID]groupweb.Place, error) {
		var ids []id.ID
		for _, c := range list {
			if c.Kind == talks.Name {
				ids = append(ids, c.ID)
			}
		}
		news, err := talk.Unread(ctx, v, ids...)
		if err != nil {
			return nil, err
		}
		out := map[id.ID]groupweb.Place{}
		for _, x := range ids {
			out[x] = groupweb.Place{URL: chatweb.URL(x), News: news[x]}
		}
		return out, nil
	}
}

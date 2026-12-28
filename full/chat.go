package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// talks is the kind of a channel with messages, and the rights that have an effect there.
var talks = group.Kind{Name: "chat", Rights: group.View | group.History | group.Write | group.StartTopic | group.MoveTopics | group.Resolve | group.DeleteOthers}

// room shows a channel of a group to the chat.
func room(groups *group.Service) func(context.Context, access.Viewer, id.ID) (chat.Place, error) {
	return func(ctx context.Context, v access.Viewer, channel id.ID) (chat.Place, error) {
		c, err := groups.Channel(ctx, v, channel)
		if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != talks.Name {
			return chat.Place{}, nil // nobody can read there, and the chat has the words for it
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
			},
			Since: c.Since,
		}, nil
	}
}

// above returns the group of a channel, for the link on the pages of the chat.
func above(groups *group.Service) func(context.Context, access.Viewer, id.ID) (ref.Card, error) {
	return func(ctx context.Context, v access.Viewer, channel id.ID) (ref.Card, error) {
		c, err := groups.Channel(ctx, v, channel)
		if err != nil {
			return ref.Card{}, err
		}
		g, err := groups.Get(ctx, v, c.Group)
		return ref.Card{Ref: ref.Of(ref.Group, c.Group), Title: g.Name, URL: group.URL(c.Group)}, err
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

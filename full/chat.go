package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
)

// talks is the kind of a channel with messages, and the rights that have an effect there.
var talks = group.Kind{Name: "chat", Rights: group.View | group.History | group.Write | group.StartTopic}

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
			Audience: c.Audience(),
			Rights: chat.Rights{
				Read:    c.Rights.Has(group.View),
				History: c.Rights.Has(group.History),
				Write:   c.Rights.Has(group.Write),
				Start:   c.Rights.Has(group.StartTopic),
			},
			Since: c.Since,
		}, nil
	}
}

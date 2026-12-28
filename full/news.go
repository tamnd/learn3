package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
)

// bulletins is the kind of a channel with posts, and the rights that have an effect there.
var bulletins = group.Kind{Name: "news", Rights: group.View | group.Write | group.StartTopic | group.DeleteOthers}

// bulletin shows a channel of a group to the posts.
func bulletin(ctx context.Context, groups *group.Service, v access.Viewer, space id.ID) (post.Channel, error) {
	c, err := groups.Channel(ctx, v, space)
	if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != bulletins.Name {
		return post.Channel{}, nil // nobody can read there, and the posts have the words for it
	}
	if err != nil {
		return post.Channel{}, err
	}
	above, err := groupOf(ctx, groups, v, space)
	return post.Channel{
		ID:       c.ID,
		Name:     c.Name,
		About:    c.About,
		Above:    above,
		Audience: c.Audience(),
		Rights: post.ChannelRights{
			Read:   c.Rights.Has(group.View),
			Start:  c.Rights.Has(group.StartTopic),
			Write:  c.Rights.Has(group.Write),
			Delete: c.Rights.Has(group.DeleteOthers),
		},
	}, err
}

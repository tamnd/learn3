package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/discuss/discussweb"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// forums is the kind of a channel with threads, and the rights that have an effect there.
var forums = group.Kind{Name: "forum", Rights: group.View | group.History | group.Write | group.StartTopic | group.DeleteOthers | group.CloseThreads}

// board shows a channel of a group to the threads.
func board(groups *group.Service) func(context.Context, access.Viewer, id.ID) (discuss.Forum, error) {
	return func(ctx context.Context, v access.Viewer, space id.ID) (discuss.Forum, error) {
		c, err := groups.Channel(ctx, v, space)
		if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != forums.Name {
			return discuss.Forum{}, nil // nobody can read there, and the threads have the words for it
		}
		if err != nil {
			return discuss.Forum{}, err
		}
		return discuss.Forum{
			ID:       c.ID,
			Name:     c.Name,
			About:    c.About,
			Audience: c.Audience(),
			Rights: discuss.ForumRights{
				Read:    c.Rights.Has(group.View),
				History: c.Rights.Has(group.History),
				Write:   c.Rights.Has(group.Write),
				Start:   c.Rights.Has(group.StartTopic),
				Delete:  c.Rights.Has(group.DeleteOthers),
				Close:   c.Rights.Has(group.CloseThreads),
			},
			Since: c.Since,
		}, nil
	}
}

// groupOf returns the group of a channel, for the links on its pages.
func groupOf(ctx context.Context, groups *group.Service, v access.Viewer, space id.ID) (ref.Card, error) {
	c, err := groups.Channel(ctx, v, space)
	if err != nil {
		return ref.Card{}, err
	}
	g, err := groups.Get(ctx, v, c.Group)
	return ref.Card{Ref: ref.Of(ref.Group, c.Group), Title: g.Name, URL: group.URL(c.Group)}, err
}

// shifts tells each feature with channels that another audience can read one.
func shifts(all ...func(*db.Tx, id.ID, access.Audience) error) func(*db.Tx, id.ID, access.Audience) error {
	return func(tx *db.Tx, channel id.ID, to access.Audience) error {
		for _, shift := range all {
			if err := shift(tx, channel, to); err != nil {
				return err
			}
		}
		return nil
	}
}

// boards adds the pages of the channels with threads to the ones of the other channels.
func boards(others func(context.Context, access.Viewer, []group.Channel) (map[id.ID]groupweb.Place, error)) func(context.Context, access.Viewer, []group.Channel) (map[id.ID]groupweb.Place, error) {
	return func(ctx context.Context, v access.Viewer, list []group.Channel) (map[id.ID]groupweb.Place, error) {
		out := map[id.ID]groupweb.Place{}
		if others != nil {
			var err error
			if out, err = others(ctx, v, list); err != nil {
				return nil, err
			}
		}
		for _, c := range list {
			if c.Kind == forums.Name {
				out[c.ID] = groupweb.Place{URL: discussweb.ForumURL(c.ID)}
			}
		}
		return out, nil
	}
}

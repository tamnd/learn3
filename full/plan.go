package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/path"
)

// schedules is the kind of a channel with a plan, and the rights that have an effect there.
var schedules = group.Kind{Name: "plan", Rights: group.View | group.EditPlan}

// schedule shows a channel of a group to the paths.
func schedule(ctx context.Context, groups *group.Service, v access.Viewer, space id.ID) (path.Channel, error) {
	c, err := groups.Channel(ctx, v, space)
	if errs.KindOf(err) == errs.NotFound || err == nil && c.Kind != schedules.Name {
		return path.Channel{}, nil // nobody can read there, and the paths have the words for it
	}
	if err != nil {
		return path.Channel{}, err
	}
	above, err := groupOf(ctx, groups, v, space)
	return path.Channel{
		ID:       c.ID,
		Name:     c.Name,
		About:    c.About,
		Above:    above,
		Audience: c.Audience(),
		Rights:   path.ChannelRights{Read: c.Rights.Has(group.View), Edit: c.Rights.Has(group.EditPlan)},
	}, err
}

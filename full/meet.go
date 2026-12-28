package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/meet"
)

// gathering shows a channel of a group to the meetings. They are in the channels with a plan, and the person who can change the plan can change them.
func gathering(ctx context.Context, groups *group.Service, v access.Viewer, space id.ID) (meet.Channel, error) {
	c, err := schedule(ctx, groups, v, space)
	return meet.Channel{ID: c.ID, Name: c.Name, Group: c.Above, Audience: c.Audience, Rights: meet.Rights{Read: c.Rights.Read, Edit: c.Rights.Edit}}, err
}

package full

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
)

// met says which sections a person read, for the cover of messages about the other ones.
func met(known *progress.Service) func(context.Context, access.Viewer, []ref.Ref) (map[ref.Ref]bool, error) {
	return func(ctx context.Context, v access.Viewer, sections []ref.Ref) (map[ref.Ref]bool, error) {
		when, err := known.WhenRead(ctx, v, sections...)
		out := make(map[ref.Ref]bool, len(when))
		for s := range when {
			out[s] = true
		}
		return out, err
	}
}

// chapters finds the chapters of the books for the rooms of the chat.
func chapters(books *libraryweb.Web) func(*http.Request, ref.Ref) (chatweb.Chapter, bool, error) {
	return func(r *http.Request, section ref.Ref) (out chatweb.Chapter, ok bool, err error) {
		x, err := books.Reader(r)
		if err != nil {
			return out, false, err
		}
		c, ok, err := x.Chapter(section)
		out = chatweb.Chapter{Thing: c.First, Number: c.Number, Name: c.Name.Plain}
		for _, s := range c.Steps {
			out.Steps = append(out.Steps, chatweb.Step{Section: s.Ref(), Number: s.Number, Title: s.Name.Plain})
		}
		return out, ok, err
	}
}

// hall returns the channel of a group that has the rooms of its chapters, or nil. It is the first chat that all members see, so the people of a group find each other in the same place.
func hall(list []group.Channel) *group.Channel {
	for i, c := range list {
		if c.Kind == talks.Name && !c.Closed {
			return &list[i]
		}
	}
	return nil
}

// door returns the address of the room for the goal of a group, or nothing.
func door(list []group.Channel) string {
	if c := hall(list); c != nil {
		return chatweb.RoomURL(c.ID)
	}
	return ""
}

// reads returns the chapter that the group of a channel reads now, when its room is in this channel.
func reads(groups *group.Service) func(*http.Request, chat.Place) (ref.Ref, error) {
	return func(r *http.Request, p chat.Place) (ref.Ref, error) {
		ctx, v := r.Context(), access.From(r.Context())
		c, err := groups.Channel(ctx, v, p.ID)
		if err != nil {
			return ref.Ref{}, err
		}
		list, err := groups.Channels(ctx, v, c.Group)
		if err != nil {
			return ref.Ref{}, err
		}
		if first := hall(list); first == nil || first.ID != p.ID {
			return ref.Ref{}, nil
		}
		goal, err := groups.Goal(ctx, v, c.Group)
		return goal.Thing, err
	}
}

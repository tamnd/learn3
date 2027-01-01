package full

import (
	"context"
	"html/template"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/room"
)

// ours returns the card of a group for its members. Another person who can see the group gets an error too, because a study room is only for members.
func ours(groups *group.Service) func(context.Context, access.Viewer, id.ID) (ref.Card, error) {
	return func(ctx context.Context, v access.Viewer, x id.ID) (ref.Card, error) {
		g, err := groups.Get(ctx, v, x)
		if err != nil {
			return ref.Card{}, err
		}
		if !g.Member {
			return ref.Card{}, errs.New(errs.Denied, "a study room is only for the members of the group")
		}
		return ref.Card{Ref: ref.Of(ref.Group, g.ID), Title: g.Name, URL: group.URL(g.ID)}, nil
	}
}

// desk connects the study rooms of groups with the pages where people work, and with the chat.
type desk struct {
	groups *group.Service
	next   func(r *http.Request, group id.ID) (string, error) // the section that a person reads next for the goal
	talks  *chatweb.Web
	pages  map[string]string // by the word for what a person does
}

// doings returns the words that have a page on this site. To read is always possible, also in a book on paper.
func (x desk) doings() (out []string) {
	for _, d := range room.Doings() {
		if x.pages[d] != "" || d == room.Read {
			out = append(out, d)
		}
	}
	return out
}

func (x desk) page(r *http.Request, group id.ID, doing string) (string, error) {
	if doing == room.Read && x.pages[doing] != "" {
		if next, err := x.next(r, group); next != "" || err != nil {
			return next, err
		}
	}
	return x.pages[doing], nil
}

// talk shows the chat of a group in the break.
func (x desk) talk(r *http.Request, group id.ID, n int, back string) (template.HTML, error) {
	list, err := x.groups.Channels(r.Context(), access.From(r.Context()), group)
	if c := hall(list); err == nil && c != nil {
		return x.talks.Corner(r, c.ID, n, back)
	}
	return "", err
}

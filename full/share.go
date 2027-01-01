package full

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat/chatweb"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share/shareweb"
	"github.com/tamnd/learn3/want/wantweb"
)

// company finds the places on the site where a person can share something: the chats of their groups and their last conversations.
type company struct {
	groups  *group.Service
	letters *direct.Service
}

// few is how many groups and how many conversations the sheet has.
const few = 6

// said is the message that a place opens with.
const said = "?text={text}%0A{url}"

func (n company) places(r *http.Request, thing ref.Card) (out []shareweb.Place, err error) {
	ctx, v := r.Context(), access.From(r.Context())
	if n.letters != nil {
		p, err := n.letters.List(ctx, v, 0)
		if err != nil {
			return nil, err
		}
		for _, c := range p.Conversations {
			if len(out) < few && c.Write && len(c.People) > 0 {
				out = append(out, shareweb.Place{Name: c.Name(), Person: c.People[0].Person, Link: chatweb.URL(c.ID) + said})
			}
		}
	}
	if n.groups == nil {
		return out, nil
	}
	in, _, err := n.groups.Mine(ctx, v)
	if err != nil {
		return nil, err
	}
	for _, g := range in[:min(few, len(in))] {
		if thing.Ref == ref.Of(ref.Group, g.ID) {
			continue // its members need no invite
		}
		list, err := n.groups.Channels(ctx, v, g.ID)
		if err != nil {
			return nil, err
		}
		if c := hall(list); c != nil && c.Rights.Has(group.Write) {
			out = append(out, shareweb.Place{Name: g.Name, Icon: "groups", Link: chatweb.URL(c.ID) + said})
		}
	}
	return out, nil
}

// send returns the page that puts a thing on the list of a friend, when a list takes the thing.
func send(thing ref.Ref) string {
	if slices.Contains(wantKinds, thing.Kind) {
		return wantweb.Send(thing)
	}
	return ""
}

// tell returns the form for a new post about a thing. A post quotes another post, and it has a card for a thing of a book. For all other things the address is in the text.
func tell(thing ref.Ref) string {
	switch thing.Kind {
	case ref.Post:
		if x, ok := thing.ID(); ok {
			return "/posts/new?quote=" + x.String()
		}
	case ref.Volume, ref.Section, ref.Concept, ref.Statement, ref.Exercise:
		return "/posts/new?about=" + url.QueryEscape(thing.String())
	}
	return "/posts/new" + said
}

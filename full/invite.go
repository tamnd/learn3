package full

import (
	"context"
	"net/http"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/group/groupweb"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/share/shareweb"
)

// guests joins the invites of the groups with the books, with the sheet for sharing, and with the sign-up.
type guests struct {
	groups *group.Service
	books  *libraryweb.Web // nil when groups have no goal
}

// invite gives the sheet what it says about an invite.
func (x guests) invite(r *http.Request, code string) (out shareweb.Invite, err error) {
	v := access.From(r.Context())
	i, err := x.groups.Look(r.Context(), v, code)
	if err != nil {
		return out, err
	}
	out = shareweb.Invite{
		Code: i.Link.Code, By: i.By, People: i.Group.Members, Member: i.Group.Member, Uses: i.Link.Uses, Ends: i.Link.Ends.In(v.Location()),
		Group: ref.Card{Ref: ref.Of(ref.Group, i.Group.ID), Title: i.Group.Name, URL: group.URL(i.Group.ID)},
	}
	if x.books == nil || i.Aim.Thing.IsZero() {
		return out, nil
	}
	books, err := x.books.Reader(r)
	if err != nil {
		return out, err
	}
	c, ok, err := books.Chapter(i.Aim.Thing)
	if ok {
		out.Look, out.Number, out.Chapter, out.Book = c.Book.Cover.Look, c.Number, c.Name.Plain, c.Book.Name.Plain
	}
	return out, err
}

// arrive lets a new person into the group of the invite that they came from. A group with rules shows them first, so there the person stays on the page of the invite.
func (x guests) arrive(ctx context.Context, person access.Viewer, next string) (string, error) {
	code, ok := strings.CutPrefix(next, "/join/")
	if !ok || strings.Contains(code, "/") {
		return next, nil
	}
	i, err := x.groups.Look(ctx, person, code)
	if err != nil {
		return "", err
	}
	if i.Group.Rules == "" {
		if _, err := x.groups.Join(ctx, person, i.Group.ID, group.Entry{Code: i.Link.Code}); err != nil {
			return "", err
		}
		return group.URL(i.Group.ID), nil
	}
	return next, nil
}

// friend returns where a person who is in no group starts the chapter after the one of a section with a friend, or nothing.
func (x guests) friend(r *http.Request, section ref.Ref) (string, error) {
	in, asked, err := x.groups.Mine(r.Context(), access.From(r.Context()))
	if err != nil || len(in)+len(asked) > 0 {
		return "", err
	}
	books, err := x.books.Reader(r)
	if err != nil {
		return "", err
	}
	c, ok, err := books.Chapter(section)
	if err != nil || !ok {
		return "", err
	}
	list, err := books.Chapters(c.Book.Ref)
	for n := range list {
		if n > 0 && list[n-1].First == c.First {
			return groupweb.Friend(list[n].First), nil
		}
	}
	return "", err
}

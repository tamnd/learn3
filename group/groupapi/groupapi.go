// Package groupapi has the JSON routes of groups.
package groupapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// The scopes of the routes for API tokens.
const (
	Read  = "groups:read"
	Write = "groups:write"
)

// Find returns the person with a handle, as account.Service.Find does.
type Find func(ctx context.Context, handle string) (id.ID, error)

// API is the feature with the routes.
type API struct {
	s    *group.Service
	find Find
}

// New returns the routes for a service.
func New(s *group.Service, find Find) *API { return &API{s, find} }

// Name returns "group.api".
func (a *API) Name() string { return "group.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[whichReq, httpx.List[group.Group]]("GET /api/v1/groups", a.groups, read, httpx.Summary("Your groups, or with the parameter which: asked for the groups that did not answer yet, public for the ones that you can find and are not in"))
	m.JSON[group.Draft, group.Group]("POST /api/v1/groups", a.create, write, httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Make a group. The template is circle, class or community"))
	m.JSON[groupReq, group.Group]("GET /api/v1/groups/{id}", a.get, read, httpx.Summary("One group"))
	m.JSON[changeReq, group.Group]("PATCH /api/v1/groups/{id}", a.change, write, httpx.Summary("Change a group. The door is open, listed or hidden"))
	m.JSON[groupReq, httpx.None]("DELETE /api/v1/groups/{id}", a.delete, write, httpx.Summary("Delete a group for all its members"))
	m.JSON[joinReq, joined]("POST /api/v1/groups/{id}/join", a.join, write, httpx.Summary("Join a group, or ask to join. The answer has member: false when you must wait. A group with rules needs agree: true"))
	m.JSON[pageReq, httpx.List[group.Member]]("GET /api/v1/groups/{id}/members", a.members, httpx.Member(), read, httpx.Summary("The members, the first one who joined comes first. Only members see them"))
	m.JSON[personReq, group.Member]("GET /api/v1/groups/{id}/members/{handle}", a.member, httpx.Member(), read, httpx.Summary("One member with their roles"))
	m.JSON[personReq, httpx.None]("DELETE /api/v1/groups/{id}/members/{handle}", a.remove, write, httpx.Summary("Take a member out of the group. With your own handle you leave it, or take back your request"))
	m.JSON[roleReq, httpx.None]("PUT /api/v1/groups/{id}/members/{handle}/roles/{role}", a.give(true), write, httpx.Summary("Give a role to a member"))
	m.JSON[roleReq, httpx.None]("DELETE /api/v1/groups/{id}/members/{handle}/roles/{role}", a.give(false), write, httpx.Summary("Take a role from a member"))
	m.JSON[personReq, httpx.None]("PUT /api/v1/groups/{id}/co-owners/{handle}", a.co(true), write, httpx.Summary("Make a member a co-owner. Only the owner can do this"))
	m.JSON[personReq, httpx.None]("DELETE /api/v1/groups/{id}/co-owners/{handle}", a.co(false), write, httpx.Summary("Make a co-owner a normal member. Only the owner can do this"))
	m.JSON[ownerReq, httpx.None]("PUT /api/v1/groups/{id}/owner", a.hand, write, httpx.Summary("Give your group to another member. You are then a co-owner"))
	m.JSON[groupReq, httpx.List[group.Role]]("GET /api/v1/groups/{id}/roles", a.roles, httpx.Member(), read, httpx.Summary("The roles of a group, the highest one first"))
	m.JSON[pageReq, httpx.List[group.Ask]]("GET /api/v1/groups/{id}/requests", a.asks, httpx.Member(), read, httpx.Summary("The people who asked to join, the first one comes first"))
	m.JSON[answerReq, httpx.None]("POST /api/v1/groups/{id}/requests/{handle}", a.answer, write, httpx.Summary("Let a person who asked into the group, or refuse them"))
	m.JSON[pageReq, httpx.List[group.Out]]("GET /api/v1/groups/{id}/removed", a.outs, httpx.Member(), read, httpx.Summary("The people who were taken out and cannot come back alone"))
	m.JSON[personReq, httpx.None]("DELETE /api/v1/groups/{id}/removed/{handle}", a.back, write, httpx.Summary("Let a person who was taken out join again"))
	m.JSON[groupReq, httpx.List[group.Link]]("GET /api/v1/groups/{id}/invites", a.invites, httpx.Member(), read, httpx.Summary("The invites that still work"))
	m.JSON[inviteReq, group.Link]("POST /api/v1/groups/{id}/invites", a.invite, write, httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Make an invite. A person uses its code to join"))
	m.JSON[codeReq, httpx.None]("DELETE /api/v1/groups/{id}/invites/{code}", a.endInvite, write, httpx.Summary("End an invite"))
}

type whichReq struct {
	Which  string `query:"which" json:"-"`
	Before id.ID  `query:"before" json:"-"`
}

type groupReq struct {
	ID id.ID `path:"id" json:"-"`
}

type changeReq struct {
	groupReq
	group.Change
}

type joinReq struct {
	groupReq
	group.Entry
}

type joined struct {
	Member bool `json:"member"`
}

type pageReq struct {
	groupReq
	Page id.ID `query:"page" json:"-"` // the field next of the page before
}

type personReq struct {
	groupReq
	Handle string `path:"handle" json:"-"`
}

type roleReq struct {
	personReq
	Role id.ID `path:"role" json:"-"`
}

type ownerReq struct {
	groupReq
	Handle string `json:"handle"`
}

type answerReq struct {
	personReq
	Accept bool `json:"accept"`
}

type inviteReq struct {
	groupReq
	group.Pass
}

type codeReq struct {
	groupReq
	Code string `path:"code" json:"-"`
}

func next(x id.ID) string {
	if x == 0 {
		return ""
	}
	return x.String()
}

func (a *API) groups(ctx context.Context, r whichReq) (out httpx.List[group.Group], err error) {
	v := access.From(ctx)
	switch r.Which {
	case "":
		out.Items, _, err = a.s.Mine(ctx, v)
	case "asked":
		_, out.Items, err = a.s.Mine(ctx, v)
	case "public":
		var p group.Page
		p, err = a.s.Public(ctx, v, r.Before)
		out.Items, out.Next = p.Groups, next(p.Next)
	default:
		err = errs.Field("which", "the parameter which is asked or public")
	}
	return out, err
}

func (a *API) create(ctx context.Context, d group.Draft) (group.Group, error) {
	return a.s.Create(ctx, access.From(ctx), d)
}

func (a *API) get(ctx context.Context, r groupReq) (group.Group, error) {
	return a.s.Get(ctx, access.From(ctx), r.ID)
}

func (a *API) change(ctx context.Context, r changeReq) (group.Group, error) {
	return a.s.Change(ctx, access.From(ctx), r.ID, r.Change)
}

func (a *API) delete(ctx context.Context, r groupReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) join(ctx context.Context, r joinReq) (joined, error) {
	in, err := a.s.Join(ctx, access.From(ctx), r.ID, r.Entry)
	return joined{in}, err
}

func (a *API) members(ctx context.Context, r pageReq) (out httpx.List[group.Member], err error) {
	list, more, err := a.s.Members(ctx, access.From(ctx), r.ID, r.Page)
	return httpx.List[group.Member]{Items: list, Next: next(more)}, err
}

// on finds the person in the address and calls do.
func (a *API) on(ctx context.Context, handle string, do func(v access.Viewer, person id.ID) error) (httpx.None, error) {
	person, err := a.find(ctx, handle)
	if err == nil {
		err = do(access.From(ctx), person)
	}
	return httpx.None{}, err
}

func (a *API) member(ctx context.Context, r personReq) (m group.Member, err error) {
	_, err = a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error {
		m, err = a.s.Member(ctx, v, r.ID, person)
		return err
	})
	return m, err
}

func (a *API) remove(ctx context.Context, r personReq) (httpx.None, error) {
	return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error {
		if person == v.User {
			return a.s.Leave(ctx, v, r.ID)
		}
		return a.s.Remove(ctx, v, r.ID, person)
	})
}

func (a *API) give(has bool) func(context.Context, roleReq) (httpx.None, error) {
	return func(ctx context.Context, r roleReq) (httpx.None, error) {
		return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error { return a.s.Give(ctx, v, r.ID, person, r.Role, has) })
	}
}

func (a *API) co(co bool) func(context.Context, personReq) (httpx.None, error) {
	return func(ctx context.Context, r personReq) (httpx.None, error) {
		return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error { return a.s.Co(ctx, v, r.ID, person, co) })
	}
}

func (a *API) hand(ctx context.Context, r ownerReq) (httpx.None, error) {
	return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error { return a.s.Hand(ctx, v, r.ID, person) })
}

func (a *API) roles(ctx context.Context, r groupReq) (out httpx.List[group.Role], err error) {
	out.Items, err = a.s.Roles(ctx, access.From(ctx), r.ID)
	return out, err
}

func (a *API) asks(ctx context.Context, r pageReq) (httpx.List[group.Ask], error) {
	list, more, err := a.s.Asks(ctx, access.From(ctx), r.ID, r.Page)
	return httpx.List[group.Ask]{Items: list, Next: next(more)}, err
}

func (a *API) answer(ctx context.Context, r answerReq) (httpx.None, error) {
	return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error { return a.s.Answer(ctx, v, r.ID, person, r.Accept) })
}

func (a *API) outs(ctx context.Context, r pageReq) (httpx.List[group.Out], error) {
	list, more, err := a.s.Outs(ctx, access.From(ctx), r.ID, r.Page)
	return httpx.List[group.Out]{Items: list, Next: next(more)}, err
}

func (a *API) back(ctx context.Context, r personReq) (httpx.None, error) {
	return a.on(ctx, r.Handle, func(v access.Viewer, person id.ID) error { return a.s.Return(ctx, v, r.ID, person) })
}

func (a *API) invites(ctx context.Context, r groupReq) (out httpx.List[group.Link], err error) {
	out.Items, err = a.s.Invites(ctx, access.From(ctx), r.ID)
	return out, err
}

func (a *API) invite(ctx context.Context, r inviteReq) (group.Link, error) {
	return a.s.Invite(ctx, access.From(ctx), r.ID, r.Pass)
}

func (a *API) endInvite(ctx context.Context, r codeReq) (httpx.None, error) {
	return httpx.None{}, a.s.EndInvite(ctx, access.From(ctx), r.ID, r.Code)
}

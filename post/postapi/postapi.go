// Package postapi has the JSON routes of posts and timelines.
package postapi

import (
	"cmp"
	"context"
	"net/http"
	"strconv"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens.
const (
	Read  = "posts:read"
	Write = "posts:write"
)

// API is the feature with the routes.
type API struct {
	s   *post.Service
	opt Options
}

// Options connects the routes with other features.
type Options struct {
	// Find returns the person with a handle, as account.Service.Find does. Without it, there is no route for the posts of a person.
	Find func(ctx context.Context, handle string) (id.ID, error)

	// List returns the people on a list, as list.Service.Members does. Without it, there is no route for the posts of a list.
	List func(ctx context.Context, v access.Viewer, list id.ID) ([]id.ID, error)

	// Tagged returns the function that finds the posts with a tag. Without it, there is no route for them.
	Tagged func(tag string) (post.Find, error)

	// About returns the function that finds the posts about a theorem, a concept or another thing. Without it, the parameter "about" is an error.
	About func(thing ref.Ref) post.Find
}

// New returns the routes for a service.
func New(s *post.Service, opt Options) *API { return &API{s, opt} }

// Name returns "post.api".
func (a *API) Name() string { return "post.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[publicReq, httpx.List[post.Post]]("GET /api/v1/posts", a.public, read, httpx.Summary("The posts for everybody, the newest first. With about, the posts and replies about one thing, as stmt:math/thm:rank-nullity. With channel, the news in one channel of a group"))
	m.JSON[post.Draft, post.Post]("POST /api/v1/posts", a.create, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Write a post, a reply or a quote. With channel, the post is news in a channel of a group"))
	m.JSON[postReq, post.Post]("GET /api/v1/posts/{id}", a.get, read, httpx.Summary("One post"))
	m.JSON[editReq, post.Post]("PATCH /api/v1/posts/{id}", a.edit, write, httpx.Summary("Change the text of a post. The old text stays in its history"))
	m.JSON[postReq, httpx.None]("DELETE /api/v1/posts/{id}", a.delete, write, httpx.Summary("Delete a post and its history"))
	m.JSON[postReq, httpx.List[post.Version]]("GET /api/v1/posts/{id}/versions", a.versions, read, httpx.Summary("All texts that a post had, the oldest first"))
	m.JSON[voteReq, post.Post]("PUT /api/v1/posts/{id}/vote", a.vote, write, httpx.Summary("Vote in the poll of a post. A vote is secret and final"))
	m.Page("GET /api/v1/posts/{id}/pictures/{n}", Picture(a.s), read, httpx.Cost(0))
	m.JSON[talkReq, talk]("GET /api/v1/posts/{id}/talk", a.talk, read, httpx.Summary("The talk that a post is in, with the replies in the order of time"))
	if a.opt.Find != nil {
		m.JSON[personReq, httpx.List[post.Post]]("GET /api/v1/people/{handle}/posts", a.of, read, httpx.Summary("The posts of a person"))
	}
	if a.opt.List != nil {
		m.JSON[listReq, httpx.List[post.Post]]("GET /api/v1/lists/{id}/posts", a.by, read, httpx.Summary("The posts of the people on a list"))
	}
	if a.opt.Tagged != nil {
		m.JSON[tagReq, httpx.List[post.Post]]("GET /api/v1/tags/{tag}/posts", a.tagged, read, httpx.Summary("The posts and replies with a tag, the newest first"))
	}
	m.JSON[pageReq, httpx.List[post.Post]]("GET /api/v1/timeline", a.following, httpx.Member(), read, httpx.Summary("The posts of the people whom you follow, and your own"))
	m.JSON[seenReq, seen]("POST /api/v1/timeline/seen", a.seen, write, httpx.Summary("Store the newest post that you saw. The answer is the newest one of the visit before"))
}

type pageReq struct {
	Before id.ID `query:"before" json:"-"`
}

type publicReq struct {
	pageReq
	About   ref.Ref `query:"about" json:"-"`
	Channel id.ID   `query:"channel" json:"-"`
}

type postReq struct {
	ID id.ID `path:"id" json:"-"`
}

// one fills the references of a post for the person who asks.
func (a *API) one(ctx context.Context, p post.Post, err error) (post.Post, error) {
	if err != nil {
		return post.Post{}, err
	}
	return p, a.s.Finish(ctx, doc.View{}, &p)
}

func (a *API) list(ctx context.Context, p post.Page, err error) (l httpx.List[post.Post], _ error) {
	if err != nil {
		return l, err
	}
	l.Items = p.Posts
	if p.Next != 0 {
		l.Next = p.Next.String()
	}
	return l, a.finish(ctx, l.Items)
}

func (a *API) finish(ctx context.Context, posts []post.Post, more ...*post.Post) error {
	for i := range posts {
		more = append(more, &posts[i])
	}
	return a.s.Finish(ctx, doc.View{}, more...)
}

func (a *API) public(ctx context.Context, r publicReq) (httpx.List[post.Post], error) {
	if r.Channel != 0 {
		if !r.About.IsZero() {
			return httpx.List[post.Post]{}, errs.Field("about", "use only one of about and channel")
		}
		_, p, err := a.s.News(ctx, access.From(ctx), r.Channel, r.Before)
		return a.list(ctx, p, err)
	}
	if !r.About.IsZero() {
		if a.opt.About == nil {
			return httpx.List[post.Post]{}, errs.Field("about", "this site cannot find the posts about a thing")
		}
		p, err := a.s.Found(ctx, access.From(ctx), a.opt.About(r.About), r.Before)
		return a.list(ctx, p, err)
	}
	p, err := a.s.Public(ctx, access.From(ctx), r.Before)
	return a.list(ctx, p, err)
}

func (a *API) following(ctx context.Context, r pageReq) (httpx.List[post.Post], error) {
	p, err := a.s.Following(ctx, access.From(ctx), r.Before)
	return a.list(ctx, p, err)
}

// Picture returns the handler for a picture of a post. The address has the values "id" and "n". The parameter "large" asks for the one with more pixels.
func Picture(s *post.Service) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		x, err := id.Parse(r.PathValue("id"))
		n, wrong := strconv.Atoi(r.PathValue("n"))
		if err = cmp.Or(err, wrong); err != nil {
			return errs.Wrap(errs.NotFound, err, "this picture does not exist, or you cannot see it")
		}
		c, err := s.Picture(r.Context(), access.From(r.Context()), x, n, r.URL.Query().Has("large"))
		if err != nil {
			return err
		}
		defer c.Close()
		return httpx.File(w, r, c, c.Kind, c.Tag)
	}
}

type tagReq struct {
	Tag string `path:"tag" json:"-"`
	pageReq
}

func (a *API) tagged(ctx context.Context, r tagReq) (httpx.List[post.Post], error) {
	find, err := a.opt.Tagged(r.Tag)
	if err != nil {
		return httpx.List[post.Post]{}, err
	}
	p, err := a.s.Found(ctx, access.From(ctx), find, r.Before)
	return a.list(ctx, p, err)
}

type personReq struct {
	Handle string `path:"handle" json:"-"`
	pageReq
}

func (a *API) of(ctx context.Context, r personReq) (httpx.List[post.Post], error) {
	person, err := a.opt.Find(ctx, r.Handle)
	if err != nil {
		return httpx.List[post.Post]{}, err
	}
	p, err := a.s.Of(ctx, access.From(ctx), person, r.Before)
	return a.list(ctx, p, err)
}

type listReq struct {
	postReq
	pageReq
}

func (a *API) by(ctx context.Context, r listReq) (httpx.List[post.Post], error) {
	people, err := a.opt.List(ctx, access.From(ctx), r.ID)
	if err != nil {
		return httpx.List[post.Post]{}, err
	}
	p, err := a.s.By(ctx, access.From(ctx), people, r.Before)
	return a.list(ctx, p, err)
}

func (a *API) create(ctx context.Context, d post.Draft) (post.Post, error) {
	p, err := a.s.Create(ctx, access.From(ctx), d)
	return a.one(ctx, p, err)
}

func (a *API) get(ctx context.Context, r postReq) (post.Post, error) {
	p, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return a.one(ctx, p, err)
}

type voteReq struct {
	postReq
	Choice int `json:"choice"` // the number of the choice, from 1
}

func (a *API) vote(ctx context.Context, r voteReq) (post.Post, error) {
	p, err := a.s.Vote(ctx, access.From(ctx), r.ID, r.Choice)
	return a.one(ctx, p, err)
}

type editReq struct {
	postReq
	post.Edit
}

func (a *API) edit(ctx context.Context, r editReq) (post.Post, error) {
	p, err := a.s.Edit(ctx, access.From(ctx), r.ID, r.Edit)
	return a.one(ctx, p, err)
}

func (a *API) delete(ctx context.Context, r postReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) versions(ctx context.Context, r postReq) (l httpx.List[post.Version], err error) {
	if l.Items, err = a.s.Versions(ctx, access.From(ctx), r.ID); err != nil {
		return l, err
	}
	return l, a.s.FinishVersions(ctx, doc.View{}, l.Items)
}

type talkReq struct {
	postReq
	From id.ID `query:"from" json:"-"`
}

type talk struct {
	Post    post.Post   `json:"post"`
	Replies []post.Post `json:"replies"`
	Earlier bool        `json:"earlier,omitzero"` // there are replies before the first one here
	Next    string      `json:"next,omitzero"`    // the value of the parameter "from" for the next part
}

func (a *API) talk(ctx context.Context, r talkReq) (talk, error) {
	t, err := a.s.Talk(ctx, access.From(ctx), r.ID, r.From)
	if err != nil {
		return talk{}, err
	}
	out := talk{Post: t.Post, Replies: t.Replies, Earlier: t.Earlier}
	if t.Next != 0 {
		out.Next = t.Next.String()
	}
	return out, a.finish(ctx, out.Replies, &out.Post)
}

type seenReq struct {
	Post id.ID `json:"post"`
}

type seen struct {
	Before id.ID `json:"before,omitzero"`
}

func (a *API) seen(ctx context.Context, r seenReq) (seen, error) {
	was, err := a.s.Visit(ctx, access.From(ctx).User, r.Post)
	return seen{was}, err
}

// Package blogapi has the JSON routes of articles.
package blogapi

import (
	"context"
	"net/http"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens.
const (
	Read  = "articles:read"
	Write = "articles:write"
)

// maxBody is enough for the longest article, also when each letter has three bytes.
const maxBody = 1 << 20

// API is the feature with the routes.
type API struct{ s *blog.Service }

// New returns the routes for a service.
func New(s *blog.Service) *API { return &API{s} }

// Name returns "blog.api".
func (a *API) Name() string { return "blog.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write, member := httpx.Scope(Read), httpx.Scope(Write), httpx.Member()
	m.JSON[listReq, httpx.List[blog.Article]]("GET /api/v1/articles", a.list, read, httpx.Summary("The public articles without their texts, the newest first. With by, the ones of a person, as kim. With about, the ones with a tag or about a concept, as tag:algebra or concept:math/rank. With followed, the ones of the people whom you follow"))
	m.JSON[articleReq, blog.Article]("GET /api/v1/articles/{id}", a.read, read, httpx.Summary("One public article"))
	m.JSON[pageReq, httpx.List[blog.Draft]]("GET /api/v1/drafts", a.mine, member, read, httpx.Summary("All your articles without their texts, also the public ones. The one that you saved last is first"))
	m.JSON[blog.Change, blog.Draft]("POST /api/v1/drafts", a.create, member, write, httpx.MaxBody(maxBody), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Write an article. Only you can read it until you publish it"))
	m.JSON[articleReq, blog.Draft]("GET /api/v1/drafts/{id}", a.get, member, read, httpx.Summary("One article of yours with the text that you work on"))
	m.JSON[saveReq, blog.Draft]("PATCH /api/v1/drafts/{id}", a.save, member, write, httpx.MaxBody(maxBody), httpx.Summary("Change the text that you work on. Send the version that you started from. Readers do not see it before you publish again"))
	m.JSON[articleReq, httpx.None]("DELETE /api/v1/drafts/{id}", a.delete, member, write, httpx.Summary("Delete an article of yours, also when it is public"))
	m.JSON[publishReq, blog.Draft]("POST /api/v1/drafts/{id}/publish", a.publish, member, write, httpx.Summary("Show an article to everybody, or the changes in it. With at, it goes out at that time. A correction says what was wrong in the text before, and the article shows it"))
	m.JSON[articleReq, blog.Draft]("POST /api/v1/drafts/{id}/unpublish", a.unpublish, member, write, httpx.Summary("Take an article back, so that only you can read it. A planned one does not go out"))
	m.JSON[httpx.None, httpx.List[blog.Arrangement]]("GET /api/v1/series", a.mySeries, member, read, httpx.Summary("Your series without their articles, the newest first. To make one, write its title into an article"))
	m.JSON[articleReq, blog.Series]("GET /api/v1/series/{id}", a.series, read, httpx.Summary("A series and its public articles in their order"))
	m.JSON[seriesReq, blog.Arrangement]("PATCH /api/v1/series/{id}", a.arrange, member, write, httpx.Summary("Change the title, the summary or the order of a series of yours. An article that is not in the new order leaves the series, and a series without articles is gone"))
}

type seriesReq struct {
	articleReq
	blog.SeriesChange
}

func (a *API) mySeries(ctx context.Context, _ httpx.None) (httpx.List[blog.Arrangement], error) {
	l, err := a.s.MySeries(ctx, access.From(ctx))
	return httpx.List[blog.Arrangement]{Items: l}, err
}

func (a *API) series(ctx context.Context, r articleReq) (blog.Series, error) {
	x, err := a.s.Series(ctx, access.From(ctx), r.ID)
	if err != nil {
		return x, err
	}
	all := make([]*blog.Article, len(x.Articles))
	for i := range x.Articles {
		all[i] = &x.Articles[i]
	}
	return x, a.s.Finish(ctx, access.From(ctx), doc.View{}, all...)
}

func (a *API) arrange(ctx context.Context, r seriesReq) (blog.Arrangement, error) {
	x, err := a.s.Arrange(ctx, access.From(ctx), r.ID, r.SeriesChange)
	if err != nil {
		return x, err
	}
	all := make([]*blog.Draft, len(x.Articles))
	for i := range x.Articles {
		all[i] = &x.Articles[i]
	}
	return x, a.s.FinishDrafts(ctx, access.From(ctx), doc.View{}, all...)
}

type pageReq struct {
	Before id.ID `query:"before" json:"-"`
}

type listReq struct {
	pageReq
	By       string  `query:"by" json:"-"`
	About    ref.Ref `query:"about" json:"-"`
	Followed bool    `query:"followed" json:"-"`
}

type articleReq struct {
	ID id.ID `path:"id" json:"-"`
}

type saveReq struct {
	articleReq
	blog.Change
}

type publishReq struct {
	articleReq
	Version int       `json:"version"` // the version that you looked at
	At      time.Time `json:"at,omitzero"`

	Correction string `json:"correction,omitzero"` // what was wrong in the text that readers saw
}

func (a *API) list(ctx context.Context, r listReq) (httpx.List[blog.Article], error) {
	v := access.From(ctx)
	var l blog.List
	var err error
	switch {
	case r.Followed:
		l, err = a.s.Followed(ctx, v, r.Before)
	case !r.About.IsZero():
		l, err = a.s.About(ctx, v, r.About, r.Before)
	case r.By != "":
		var p access.Person
		if p, err = a.s.Writer(ctx, r.By); err == nil {
			l, err = a.s.By(ctx, v, p.ID, r.Before)
		}
	default:
		l, err = a.s.All(ctx, v, r.Before)
	}
	if err != nil {
		return httpx.List[blog.Article]{}, err
	}
	out := httpx.List[blog.Article]{Items: l.Articles}
	if l.Next != 0 {
		out.Next = l.Next.String()
	}
	all := make([]*blog.Article, len(l.Articles))
	for i := range l.Articles {
		all[i] = &l.Articles[i]
	}
	return out, a.s.Finish(ctx, v, doc.View{}, all...)
}

func (a *API) read(ctx context.Context, r articleReq) (blog.Article, error) {
	x, err := a.s.Read(ctx, access.From(ctx), r.ID)
	if err != nil {
		return blog.Article{}, err
	}
	return x, a.s.Finish(ctx, access.From(ctx), doc.View{}, &x)
}

func (a *API) mine(ctx context.Context, r pageReq) (httpx.List[blog.Draft], error) {
	l, err := a.s.Mine(ctx, access.From(ctx), r.Before)
	if err != nil {
		return httpx.List[blog.Draft]{}, err
	}
	out := httpx.List[blog.Draft]{Items: l.Drafts}
	if l.Next != 0 {
		out.Next = l.Next.String()
	}
	all := make([]*blog.Draft, len(l.Drafts))
	for i := range l.Drafts {
		all[i] = &l.Drafts[i]
	}
	return out, a.s.FinishDrafts(ctx, access.From(ctx), doc.View{}, all...)
}

// one fills the references of a draft.
func (a *API) one(ctx context.Context, d blog.Draft, err error) (blog.Draft, error) {
	if err != nil {
		return blog.Draft{}, err
	}
	return d, a.s.FinishDrafts(ctx, access.From(ctx), doc.View{}, &d)
}

func (a *API) create(ctx context.Context, c blog.Change) (blog.Draft, error) {
	d, err := a.s.Create(ctx, access.From(ctx), c)
	return a.one(ctx, d, err)
}

func (a *API) get(ctx context.Context, r articleReq) (blog.Draft, error) {
	d, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return a.one(ctx, d, err)
}

func (a *API) save(ctx context.Context, r saveReq) (blog.Draft, error) {
	d, err := a.s.Save(ctx, access.From(ctx), r.ID, r.Change)
	return a.one(ctx, d, err)
}

func (a *API) delete(ctx context.Context, r articleReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) publish(ctx context.Context, r publishReq) (d blog.Draft, err error) {
	if r.At.IsZero() {
		d, err = a.s.Publish(ctx, access.From(ctx), r.ID, r.Version, r.Correction)
	} else {
		d, err = a.s.Schedule(ctx, access.From(ctx), r.ID, r.Version, r.At)
	}
	return a.one(ctx, d, err)
}

func (a *API) unpublish(ctx context.Context, r articleReq) (blog.Draft, error) {
	d, err := a.s.Unpublish(ctx, access.From(ctx), r.ID)
	return a.one(ctx, d, err)
}

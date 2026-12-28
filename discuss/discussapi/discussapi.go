// Package discussapi has the JSON routes of questions, comments, talks, reports of errors and checks of proofs.
package discussapi

import (
	"context"
	"net/http"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The scopes of the routes for API tokens.
const (
	Read  = "threads:read"
	Write = "threads:write"
)

// Options connects the routes with other features.
type Options struct {
	// Names returns all names of a thing, the old ones too. Without it, the parameter "about" finds only the name that a question has.
	Names func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error)

	// Find returns the person with a handle, as account.Service.Find does. Without it, the parameter "by" is an error.
	Find func(ctx context.Context, handle string) (id.ID, error)
}

// API is the feature with the routes.
type API struct {
	s   *discuss.Service
	opt Options
}

// New returns the routes for a service.
func New(s *discuss.Service, opt Options) *API { return &API{s, opt} }

// Name returns "discuss.api".
func (a *API) Name() string { return "discuss.api" }

// Routes adds the routes.
func (a *API) Routes(m *httpx.Mux) {
	read, write := httpx.Scope(Read), httpx.Scope(Write)
	m.JSON[listReq, httpx.List[discuss.Thread]]("GET /api/v1/threads", a.list, read, httpx.Summary("The questions, the one with the newest text first. With about, the questions about one thing, as exercise:math/exr:rank. With open, only the ones without a marked answer. With talks, the talks about the prompts of a text instead. With errors, the reports of errors in the books instead, and open then means the unfinished ones. With proofs, the proofs that people gave to others instead, and open then means the ones that need a check. With near, the open questions about concepts that you know, the oldest one first. With channel, the threads of a channel of a group instead"))
	m.JSON[discuss.Draft, discuss.Thread]("POST /api/v1/threads", a.ask, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Ask a question. With channel, the question goes to a channel of a group, and there the kind discussion starts a thread that is not a question"))
	m.JSON[threadReq, discuss.Thread]("GET /api/v1/threads/{id}", a.get, read, httpx.Summary("One question, without its answers"))
	m.JSON[changeReq, discuss.Thread]("PATCH /api/v1/threads/{id}", a.change, write, httpx.Summary("Change a question. The old text stays in its history"))
	m.JSON[threadReq, httpx.None]("DELETE /api/v1/threads/{id}", a.delete, write, httpx.Summary("Delete a question and its history. The answers of other people stay"))
	m.JSON[threadReq, httpx.List[discuss.Version]]("GET /api/v1/threads/{id}/versions", a.versions, read, httpx.Summary("All texts that a question had, the oldest first"))
	m.JSON[talkReq, discuss.Talk]("GET /api/v1/threads/{id}/comments", a.talk, read, httpx.Summary("A question with a page of its answers and their replies, in the order of the page"))
	m.JSON[sayReq, discuss.Comment]("POST /api/v1/threads/{id}/comments", a.say, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Answer a question, or reply to an answer"))
	m.JSON[markReq, discuss.Thread]("PUT /api/v1/threads/{id}/answer", a.mark, write, httpx.Summary("Mark the answer that solved your question. On a proof, agree with a check that found a fault"))
	m.JSON[threadReq, httpx.None]("DELETE /api/v1/threads/{id}/answer", a.unmark, write, httpx.Summary("Take the mark away from the answer"))
	m.JSON[closedReq, discuss.Thread]("PUT /api/v1/threads/{id}/closed", a.closed, write, httpx.Summary("Close a thread in a channel for new answers, or open it again, as a person who looks after the channel"))
	m.JSON[threadReq, discuss.Comment]("GET /api/v1/comments/{id}", a.comment, read, httpx.Summary("One answer or reply"))
	m.JSON[editReq, discuss.Comment]("PATCH /api/v1/comments/{id}", a.edit, write, httpx.Summary("Change an answer or a reply. The old text stays in its history"))
	m.JSON[threadReq, httpx.None]("DELETE /api/v1/comments/{id}", a.deleteComment, write, httpx.Summary("Delete an answer or a reply and its history"))
	m.JSON[threadReq, httpx.List[discuss.Version]]("GET /api/v1/comments/{id}/versions", a.commentVersions, read, httpx.Summary("All texts that an answer or a reply had, the oldest first"))
	m.JSON[roomReq, discuss.Talk]("GET /api/v1/talk", a.room, read, httpx.Summary("A page of the comments under a thing, as article:42. With n, the talk about the prompt with that number at the end of a page of a book"))
	m.JSON[sayInReq, discuss.Comment]("POST /api/v1/talk", a.sayIn, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Write a comment, or reply to one"))
	m.JSON[closeReq, discuss.Thread]("PATCH /api/v1/talk", a.close, write, httpx.Summary("Close the comments under your own text, or open them again"))
	m.JSON[discuss.Fault, discuss.Thread]("POST /api/v1/errors", a.report, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Report an error in a section, a statement or an exercise of a book. The report is a thread, so the routes of threads read, change and delete it"))
	m.JSON[sortReq, discuss.Thread]("PATCH /api/v1/errors/{id}", a.sort, write, httpx.Summary("Change the state of a report, as an editor. An API token does not have this right"))
	m.JSON[rightReq, discuss.Thread]("PUT /api/v1/errors/{id}/right", a.right, write, httpx.Summary("Say if a changed text is right now, as the person who sent the report"))
	m.JSON[discuss.Submission, discuss.Thread]("POST /api/v1/proofs", a.submit, write, httpx.Cost(3), httpx.Status(http.StatusCreated), httpx.Once(), httpx.Summary("Give the proof of one of your finished attempts to other people for a check. The proof is a thread, so the routes of threads read, change and delete it"))
	m.JSON[checkReq, discuss.Comment]("PUT /api/v1/threads/{id}/check", a.check, write, httpx.Cost(3), httpx.Summary("Write your check of a proof: a verdict (correct, gap, wrong or unsure), and remarks on its steps. A second time, it takes the place of your first one"))
}

type threadReq struct {
	ID id.ID `path:"id" json:"-"`
}

type listReq struct {
	About   ref.Ref `query:"about" json:"-"`
	Open    bool    `query:"open" json:"-"`
	Talks   bool    `query:"talks" json:"-"`
	Errors  bool    `query:"errors" json:"-"`
	Proofs  bool    `query:"proofs" json:"-"`
	By      string  `query:"by" json:"-"`
	Near    bool    `query:"near" json:"-"`
	Channel id.ID   `query:"channel" json:"-"`
	Before  id.ID   `query:"before" json:"-"`
}

func (a *API) list(ctx context.Context, r listReq) (l httpx.List[discuss.Thread], err error) {
	q := discuss.Query{Open: r.Open, Talks: r.Talks, Errors: r.Errors, Proofs: r.Proofs, Near: r.Near, Channel: r.Channel, Before: r.Before}
	if !r.About.IsZero() {
		q.About = []ref.Ref{r.About}
		if a.opt.Names != nil {
			if q.About, err = a.opt.Names(ctx, r.About); err != nil {
				return l, err
			}
		}
	}
	if r.By != "" {
		if a.opt.Find == nil {
			return l, errs.Field("by", "this site cannot find the questions of a person")
		}
		if q.By, err = a.opt.Find(ctx, r.By); err != nil {
			return l, err
		}
	}
	page, err := a.s.List(ctx, access.From(ctx), q)
	if err != nil {
		return l, err
	}
	l.Items = page.Threads
	if page.Next != 0 {
		l.Next = page.Next.String()
	}
	all := make([]*discuss.Thread, len(l.Items))
	for i := range l.Items {
		all[i] = &l.Items[i]
	}
	return l, a.s.Finish(ctx, doc.View{}, all)
}

// one fills the references of a question for the person who asks.
func (a *API) one(ctx context.Context, t discuss.Thread, err error) (discuss.Thread, error) {
	if err != nil {
		return discuss.Thread{}, err
	}
	return t, a.s.Finish(ctx, doc.View{}, []*discuss.Thread{&t})
}

func (a *API) said(ctx context.Context, c discuss.Comment, err error) (discuss.Comment, error) {
	if err != nil {
		return discuss.Comment{}, err
	}
	return c, a.s.Finish(ctx, doc.View{}, nil, &c)
}

func (a *API) ask(ctx context.Context, d discuss.Draft) (discuss.Thread, error) {
	t, err := a.s.Ask(ctx, access.From(ctx), d)
	return a.one(ctx, t, err)
}

func (a *API) get(ctx context.Context, r threadReq) (discuss.Thread, error) {
	t, err := a.s.Get(ctx, access.From(ctx), r.ID)
	return a.one(ctx, t, err)
}

type changeReq struct {
	threadReq
	discuss.Change
}

func (a *API) change(ctx context.Context, r changeReq) (discuss.Thread, error) {
	t, err := a.s.Change(ctx, access.From(ctx), r.ID, r.Change)
	return a.one(ctx, t, err)
}

func (a *API) delete(ctx context.Context, r threadReq) (httpx.None, error) {
	return httpx.None{}, a.s.Delete(ctx, access.From(ctx), r.ID)
}

func (a *API) history(ctx context.Context, list []discuss.Version, err error) (httpx.List[discuss.Version], error) {
	if err != nil {
		return httpx.List[discuss.Version]{}, err
	}
	return httpx.List[discuss.Version]{Items: list}, a.s.FinishVersions(ctx, doc.View{}, list)
}

func (a *API) versions(ctx context.Context, r threadReq) (httpx.List[discuss.Version], error) {
	list, err := a.s.Versions(ctx, access.From(ctx), r.ID)
	return a.history(ctx, list, err)
}

type talkReq struct {
	threadReq
	Page int `query:"page" json:"-"`
}

func (a *API) talk(ctx context.Context, r talkReq) (discuss.Talk, error) {
	t, err := a.s.Talk(ctx, access.From(ctx), r.ID, r.Page)
	return a.page(ctx, t, err)
}

// page fills the references in a page of a question or a room.
func (a *API) page(ctx context.Context, t discuss.Talk, err error) (discuss.Talk, error) {
	if err != nil {
		return t, err
	}
	return t, a.s.Finish(ctx, doc.View{}, []*discuss.Thread{&t.Thread}, t.Comments()...)
}

type sayReq struct {
	threadReq
	discuss.Say
}

func (a *API) say(ctx context.Context, r sayReq) (discuss.Comment, error) {
	c, err := a.s.Say(ctx, access.From(ctx), r.ID, r.Say)
	return a.said(ctx, c, err)
}

type closedReq struct {
	threadReq
	Closed bool `json:"closed"`
}

func (a *API) closed(ctx context.Context, r closedReq) (discuss.Thread, error) {
	if err := a.s.CloseThread(ctx, access.From(ctx), r.ID, r.Closed); err != nil {
		return discuss.Thread{}, err
	}
	return a.get(ctx, r.threadReq)
}

type markReq struct {
	threadReq
	Answer id.ID `json:"answer"`
}

func (a *API) mark(ctx context.Context, r markReq) (discuss.Thread, error) {
	if r.Answer == 0 {
		return discuss.Thread{}, errs.Field("answer", "write the id of the answer")
	}
	if err := a.s.Mark(ctx, access.From(ctx), r.ID, r.Answer); err != nil {
		return discuss.Thread{}, err
	}
	return a.get(ctx, r.threadReq)
}

func (a *API) unmark(ctx context.Context, r threadReq) (httpx.None, error) {
	return httpx.None{}, a.s.Mark(ctx, access.From(ctx), r.ID, 0)
}

func (a *API) comment(ctx context.Context, r threadReq) (discuss.Comment, error) {
	c, err := a.s.Comment(ctx, access.From(ctx), r.ID)
	return a.said(ctx, c, err)
}

type editReq struct {
	threadReq
	discuss.Edit
}

func (a *API) edit(ctx context.Context, r editReq) (discuss.Comment, error) {
	c, err := a.s.Edit(ctx, access.From(ctx), r.ID, r.Edit)
	return a.said(ctx, c, err)
}

func (a *API) deleteComment(ctx context.Context, r threadReq) (httpx.None, error) {
	return httpx.None{}, a.s.DeleteComment(ctx, access.From(ctx), r.ID)
}

func (a *API) commentVersions(ctx context.Context, r threadReq) (httpx.List[discuss.Version], error) {
	list, err := a.s.CommentVersions(ctx, access.From(ctx), r.ID)
	return a.history(ctx, list, err)
}

type roomReq struct {
	About ref.Ref `query:"about" json:"-"`
	N     int     `query:"n" json:"-"`
	Page  int     `query:"page" json:"-"`
}

func (a *API) room(ctx context.Context, r roomReq) (discuss.Talk, error) {
	t, err := a.s.Room(ctx, access.From(ctx), discuss.Spot{About: r.About, N: r.N}, r.Page)
	return a.page(ctx, t, err)
}

type sayInReq struct {
	discuss.Spot
	discuss.Say
}

func (a *API) sayIn(ctx context.Context, r sayInReq) (discuss.Comment, error) {
	c, err := a.s.SayIn(ctx, access.From(ctx), r.Spot, r.Say)
	return a.said(ctx, c, err)
}

type closeReq struct {
	About  ref.Ref `json:"about"`
	Closed bool    `json:"closed"`
}

func (a *API) close(ctx context.Context, r closeReq) (discuss.Thread, error) {
	spot := discuss.Spot{About: r.About}
	if err := a.s.Close(ctx, access.From(ctx), spot, r.Closed); err != nil {
		return discuss.Thread{}, err
	}
	t, err := a.s.Room(ctx, access.From(ctx), spot, 1)
	return a.one(ctx, t.Thread, err)
}

func (a *API) report(ctx context.Context, f discuss.Fault) (discuss.Thread, error) {
	t, err := a.s.Report(ctx, access.From(ctx), f)
	return a.one(ctx, t, err)
}

type sortReq struct {
	threadReq
	discuss.Sorting
}

func (a *API) sort(ctx context.Context, r sortReq) (discuss.Thread, error) {
	t, err := a.s.Sort(ctx, access.From(ctx), r.ID, r.Sorting)
	return a.one(ctx, t, err)
}

type rightReq struct {
	threadReq
	Right bool `json:"right"`
}

func (a *API) right(ctx context.Context, r rightReq) (discuss.Thread, error) {
	t, err := a.s.Right(ctx, access.From(ctx), r.ID, r.Right)
	return a.one(ctx, t, err)
}

func (a *API) submit(ctx context.Context, n discuss.Submission) (discuss.Thread, error) {
	t, err := a.s.Submit(ctx, access.From(ctx), n)
	return a.one(ctx, t, err)
}

type checkReq struct {
	threadReq
	discuss.Checking
}

func (a *API) check(ctx context.Context, r checkReq) (discuss.Comment, error) {
	c, err := a.s.Check(ctx, access.From(ctx), r.ID, r.Checking)
	return a.said(ctx, c, err)
}

// Package discussweb has the pages of questions, the comments under a thing, the talks about prompts, the reports of errors and the checks of proofs: the lists, a page with its texts, and the forms.
package discussweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/discuss"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// React shows the reactions below each text. Without it there are none.
	React ui.Reactor

	// Names returns all names of a thing, the old ones too. For a section of a book it can also return the things in the section. Without it, a list about a thing has only the questions with its own name.
	Names func(ctx context.Context, thing ref.Ref) ([]ref.Ref, error)

	// Opened says which exercises the viewer finished. The answers with the solution of another exercise are closed, and a click opens them.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Work returns the last text that the viewer wrote about an exercise. The form for a question can take it. It is empty when there is none.
	Work func(r *http.Request, exercise ref.Ref) (string, error)

	// Talks says that the site has texts with prompts. Then there is a list of the talks about them.
	Talks bool

	// Source says where the source of a thing in a book is. It is the zero value when nobody can write an issue there. With it, the site takes reports of errors in books.
	Source func(ctx context.Context, thing ref.Ref) (Source, error)

	// Proofs says that people can give their proofs to other people for a check. The options of the service need Attempt then.
	Proofs bool

	// Near says that the service knows which questions a person can perhaps answer. Then there is a list of them.
	Near bool

	// Wishes is the address of the page where a person can ask for one such question a day. It is empty when the site does not have it.
	Wishes string

	// Places shows the things that the questions in a feed are about, as HTML. A thing without an entry is a link.
	Places func(r *http.Request, cards []ref.Card) (map[ref.Ref]template.HTML, error)

	// Above returns the name and the address of the group that a channel belongs to. With it, there are pages for the threads in channels, and the options of the service need Forums then.
	Above func(ctx context.Context, v access.Viewer, f discuss.Forum) (ref.Card, error)

	// Aside returns the address of the page about a channel. Without it, the page of the channel has no such link.
	Aside func(f discuss.Forum) string

	// URL is the address of the site for the links that people copy.
	URL string

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *discuss.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *discuss.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("discuss", files, ui.Link{URL: "/questions", Key: "g p", Word: "questions", Icon: "questions", Order: 32, Group: "people", Writes: true, Also: []string{"/threads", "/comments", "/talk"}},
		ui.Link{URL: "/threads/new", Word: "question", Icon: "questions", Order: 83, New: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "discuss.web".
func (a *Web) Name() string { return "discuss.web" }

// maxBody is enough for the longest texts of a question, also when each letter has three bytes and the form has nine for each.
const maxBody = 1 << 20

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /questions", a.all)
	m.Page("GET /questions/open", a.open)
	m.Page("GET /questions/yours", a.yours, httpx.Member())
	m.Page("GET /questions/talks", a.talks)
	if a.opt.Near {
		m.Page("GET /questions/near", a.near, httpx.Member())
	}
	if a.opt.Source != nil {
		m.Page("GET /questions/errors", a.errors)
		m.Page("GET /questions/errors/new", a.faultPage, httpx.Member())
		m.Page("POST /questions/errors", a.fault, httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))
		m.Page("POST /threads/{id}/sort", a.sort, httpx.Member())
		m.Page("POST /threads/{id}/right", a.right, httpx.Member())
	}
	if a.opt.Proofs {
		m.Page("GET /questions/proofs", a.proofs)
		m.Page("GET /questions/proofs/new", a.givePage, httpx.Member())
		m.Page("POST /questions/proofs", a.give, httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))
		m.Page("GET /threads/{id}/check", a.checkPage, httpx.Member())
		m.Page("POST /threads/{id}/check", a.check, httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))
	}

	if a.opt.Above != nil {
		m.Page("GET /forum/{channel}", a.channel("all"))
		m.Page("GET /forum/{channel}/open", a.channel("open"))
		m.Page("GET /forum/{channel}/yours", a.channel("yours"), httpx.Member())
		m.Page("POST /threads/{id}/close", a.shut, httpx.Member())
	}

	m.Page("GET /talk", keyed(a.room))
	m.Page("POST /talk", keyed(a.sayIn), httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))
	m.Page("POST /talk/close", keyed(a.close), httpx.Member())

	m.Page("GET /threads/new", a.askPage, httpx.Member())
	m.Page("POST /threads", a.ask, httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))
	m.Page("GET /threads/{id}", a.talk)
	m.Page("GET /threads/{id}/edit", a.changePage, httpx.Member())
	m.Page("POST /threads/{id}/edit", a.change, httpx.Member(), httpx.MaxBody(maxBody))
	m.Page("GET /threads/{id}/delete", a.sureThread, httpx.Member())
	m.Page("POST /threads/{id}/delete", a.deleteThread, httpx.Member())
	m.Page("GET /threads/{id}/history", a.threadHistory)
	m.Page("POST /threads/{id}/mark", a.mark, httpx.Member())
	m.Page("POST /threads/{id}/comments", a.say, httpx.Member(), httpx.Cost(3), httpx.MaxBody(maxBody))

	m.Page("GET /comments/{id}", keyed(a.find))
	m.Page("GET /comments/{id}/reply", keyed(a.replyPage), httpx.Member())
	m.Page("GET /comments/{id}/edit", keyed(a.editPage), httpx.Member())
	m.Page("POST /comments/{id}/edit", keyed(a.edit), httpx.Member(), httpx.MaxBody(maxBody))
	m.Page("GET /comments/{id}/delete", keyed(a.sureComment), httpx.Member())
	m.Page("POST /comments/{id}/delete", keyed(a.deleteComment), httpx.Member())
	m.Page("GET /comments/{id}/history", keyed(a.commentHistory))
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

func (a *Web) view(r *http.Request) doc.View {
	return doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}
}

var errPage = errs.New(errs.NotFound, "this page does not exist")

// number reads an id from an address. A broken one is a page that does not exist.
func number(s string) (id.ID, error) {
	if s == "" {
		return 0, nil
	}
	x, err := id.Parse(s)
	if err != nil {
		return 0, errPage
	}
	return x, nil
}

// thing reads a reference from an address.
func thing(s string) (ref.Ref, error) {
	if s == "" {
		return ref.Ref{}, nil
	}
	x, err := ref.Parse(s)
	if err != nil {
		return x, errPage
	}
	return x, nil
}

func (a *Web) names(ctx context.Context, x ref.Ref) ([]ref.Ref, error) {
	if a.opt.Names == nil {
		return []ref.Ref{x}, nil
	}
	return a.opt.Names(ctx, x)
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// questions is a page with a list.
type questions struct {
	Tab     string // all, open, near, yours, talks, errors or proofs
	Near    bool   // there is a list of the questions that the person can perhaps answer
	Wishes  string // where a person can ask for one of them a day
	Talks   bool   // there is a list of the talks
	Errors  bool   // there is a list of the errors in the books
	Proofs  bool   // there is a list of the proofs
	Every   bool   // the list has the finished reports or the checked proofs too
	Other   string // the address of the list with them, or without them
	About   *ref.Card
	Query   string // the parameter "about" for the links to the other lists
	Ask     string // the address of the form, or empty
	Threads []discuss.Thread
	Before  bool // this is not the first page
	Next    string
}

func (a *Web) all(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "all", discuss.Query{})
}

func (a *Web) open(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "open", discuss.Query{Open: true})
}

func (a *Web) near(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "near", discuss.Query{Near: true})
}

func (a *Web) yours(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "yours", discuss.Query{By: viewer(r).User, All: true})
}

func (a *Web) talks(w http.ResponseWriter, r *http.Request) error {
	return a.list(w, r, "talks", discuss.Query{Talks: true})
}

func (a *Web) list(w http.ResponseWriter, r *http.Request, tab string, q discuss.Query) (err error) {
	if q.Before, err = number(r.URL.Query().Get("before")); err != nil {
		return err
	}
	about, err := thing(r.URL.Query().Get("about"))
	if err != nil {
		return err
	}
	d := questions{Tab: tab, Near: a.opt.Near, Wishes: a.opt.Wishes, Talks: a.opt.Talks, Errors: a.opt.Source != nil, Proofs: a.opt.Proofs, Before: q.Before != 0, Ask: ask(about)}
	more := url.Values{}
	if !about.IsZero() {
		if d.About, err = a.s.About(r.Context(), viewer(r), about); err != nil {
			return errPage
		}
		if q.About, err = a.names(r.Context(), about); err != nil {
			return err
		}
		more.Set("about", about.String())
		d.Query = "?" + more.Encode()
	}
	if q.Errors || q.Proofs {
		d.Every, d.Ask, d.Other = !q.Open, "", add(r.URL.Path+d.Query, url.Values{"all": {"1"}})
		if d.Every {
			d.Other = r.URL.Path + d.Query
			more.Set("all", "1")
		}
		if q.Errors && !about.IsZero() {
			d.Ask = tell(about, "")
		}
	}
	page, err := a.s.List(r.Context(), viewer(r), q)
	if err != nil {
		return err
	}
	if d.Threads, err = a.finish(r, page.Threads); err != nil {
		return err
	}
	if page.Next != 0 {
		more.Set("before", page.Next.String())
		d.Next = r.URL.Path + "?" + more.Encode()
	}
	return a.web.Show(w, r, "questions", d)
}

// ask returns the address of the form for a question about a thing.
func ask(about ref.Ref) string {
	if about.IsZero() {
		return "/threads/new"
	}
	return "/threads/new?about=" + url.QueryEscape(about.String())
}

// finish fills the cards of questions for a list.
func (a *Web) finish(r *http.Request, list []discuss.Thread) ([]discuss.Thread, error) {
	all := make([]*discuss.Thread, len(list))
	for i := range list {
		// A list shows no text, so nobody has to find the things in it.
		list[i].HTML, list[i].TriedHTML = "", ""
		all[i] = &list[i]
	}
	return list, a.s.Finish(r.Context(), a.view(r), all)
}

// boxSize is the number of questions in the box on the page of a thing.
const boxSize = 5

type box struct {
	Threads  []discuss.Thread
	Ask, All string
}

// Box returns the questions about a thing and the link to ask one, as HTML for the page of the thing.
func (a *Web) Box(r *http.Request, about ref.Ref) (template.HTML, error) {
	list, err := a.named(r, about, boxSize+1)
	if err != nil {
		return "", err
	}
	d := box{Ask: ask(about)}
	if len(list) > boxSize {
		list, d.All = list[:boxSize], "/questions?about="+url.QueryEscape(about.String())
	}
	d.Threads = list
	return a.web.Form(r, "box", d)
}

// Tagged returns the questions, reports and proofs that the function finds, with the link to the older ones, as HTML for the page of a tag. The address of the request can have the parameter "before".
func (a *Web) Tagged(r *http.Request, find func(ctx context.Context, v access.Viewer, before id.ID) (list []id.ID, next id.ID, err error)) (template.HTML, error) {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return "", err
	}
	ids, next, err := find(r.Context(), viewer(r), before)
	if err != nil {
		return "", err
	}
	d := struct {
		Threads []discuss.Thread
		Next    string
	}{}
	if d.Threads, err = a.s.Some(r.Context(), viewer(r), ids); err != nil {
		return "", err
	}
	if d.Threads, err = a.finish(r, d.Threads); err != nil {
		return "", err
	}
	if next != 0 {
		more := r.URL.Query()
		more.Set("before", next.String())
		d.Next = "?" + more.Encode()
	}
	return a.web.Part(r, "tagged", d)
}

// single is a question in a list with things of other features.
type single struct {
	discuss.Thread
	Report bool
	Back   string
	Place  template.HTML // the thing that the question is about
	Tries  bool          // the text is what the person tried
	Body   string
}

// Each returns questions as HTML, each one alone, for a list with things of other features.
func (a *Web) Each(r *http.Request, list []discuss.Thread) (map[id.ID]template.HTML, error) {
	all := make([]*discuss.Thread, len(list))
	for i := range list {
		all[i] = &list[i]
	}
	if err := a.s.Finish(r.Context(), a.view(r), all); err != nil {
		return nil, err
	}
	var cards []ref.Card
	for _, t := range list {
		if t.Card != nil && !slices.ContainsFunc(cards, func(c ref.Card) bool { return c.Ref == t.Card.Ref }) {
			cards = append(cards, *t.Card)
		}
	}
	var places map[ref.Ref]template.HTML
	if a.opt.Places != nil && len(cards) > 0 {
		var err error
		if places, err = a.opt.Places(r, cards); err != nil {
			return nil, err
		}
	}
	out := map[id.ID]template.HTML{}
	for _, t := range list {
		d := single{Thread: t, Report: a.text(r, t.Author.ID).Report, Back: r.URL.RequestURI(), Body: t.HTML}
		if t.Card != nil {
			d.Place = places[t.Card.Ref]
		}
		// The work on an exercise stays on the page of the question, where a person opens it.
		if t.TriedHTML != "" && t.About.Kind != ref.Exercise {
			d.Tries, d.Body = true, t.TriedHTML
		}
		var err error
		if out[t.ID], err = a.web.Part(r, "single", d); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// named returns the newest questions about a thing. Only the ones that name it in their text have a card, because the page is about the thing.
func (a *Web) named(r *http.Request, about ref.Ref, limit int) ([]discuss.Thread, error) {
	names, err := a.names(r.Context(), about)
	if err != nil {
		return nil, err
	}
	list, err := a.s.Named(r.Context(), viewer(r), names, limit)
	if err != nil {
		return nil, err
	}
	if list, err = a.finish(r, list); err != nil {
		return nil, err
	}
	for i := range list {
		if slices.Contains(names, list[i].About) {
			list[i].Card = nil
		}
	}
	return list, nil
}

// text is a question, an answer or a reply as a page shows it.
type text struct {
	Member bool // the viewer can write
	Mine   bool
	Owner  bool   // the viewer can delete it, because it is a comment under their text, or because they look after the channel
	Fixed  bool   // the author cannot change it now, because they cannot write in the channel
	Report bool   // the menu has an entry to report it
	Key    string // the end of each address, with the secret of a shared note
	Only   bool   // there are no links to reply, mark and react
	Back   string // the page and the place in it, for a form in the text

	Reactions template.HTML
}

// menu is the menu of a text.
type menu struct {
	text
	At     string // the address of the text
	Object ref.Ref
}

// question is the first text of a page.
type question struct {
	discuss.Thread
	text
	Steps []step // only on the page of a proof
}

// Menu returns the menu of the question.
func (q question) Menu() menu { return menu{q.text, q.URL(), ref.Of(ref.Thread, q.ID)} }

// answer is an answer or a reply.
type answer struct {
	discuss.Comment
	text
	Asker  bool // the person who asked, or who sent the report, wrote it
	Error  bool // it is a comment on a report of an error
	Writer bool // the author of the proof, or of the thing that the comments are under, wrote it
	Closed bool // it has the solution of an exercise that the viewer did not finish
	Open   bool // the address leads into the closed part
	Marks  bool // the viewer can mark it, or take the mark away

	Replies []answer
}

// Menu returns the menu of the answer.
func (c answer) Menu() menu {
	return menu{c.text, "/comments/" + c.ID.String(), ref.Of(ref.Comment, c.ID)}
}

func (a *Web) text(r *http.Request, author id.ID) text {
	v := viewer(r)
	mine := v.SignedIn() && author == v.User
	return text{Member: v.SignedIn(), Mine: mine, Report: a.opt.Report && v.SignedIn() && !mine}
}

// rule changes what the viewer can do with a text in a channel. It changes nothing outside of a channel.
func (t *text) rule(may *discuss.May) {
	if may == nil {
		return
	}
	t.Member, t.Fixed, t.Owner = may.Answer, !may.Edit, t.Owner || may.Delete && !t.Mine
}

type talk struct {
	In       *forum
	Question question
	Answers  []answer
	Page     int
	Pages    int
	Prev     string
	Next     string
	Form     *draft // nil when the viewer cannot answer
}

// Shows returns the thread for the preview of a link to the page.
func (d talk) Shows() ref.Ref { return ref.Of(ref.Thread, d.Question.ID) }

// add puts parameters behind an address, which can have some already.
func add(address string, more url.Values) string {
	switch {
	case len(more) == 0:
		return address
	case strings.Contains(address, "?"):
		return address + "&" + more.Encode()
	}
	return address + "?" + more.Encode()
}

// page returns the address of a page of a question or a room.
func page(address string, n int) string {
	if n > 1 {
		return add(address, url.Values{"page": {strconv.Itoa(n)}})
	}
	return address
}

func (a *Web) talk(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("page")) // the service takes the first page for zero
	open, _ := id.Parse(r.URL.Query().Get("open"))  // no answer has the id zero
	t, err := a.s.Talk(r.Context(), viewer(r), x, n)
	if err != nil {
		return err
	}
	if t.Thread.Kind.Room() {
		return to(w, r, page(t.Thread.URL(), t.Page))
	}
	switch t.Thread.Kind {
	case discuss.Erratum:
		d, err := a.erratum(r, t)
		if err != nil {
			return err
		}
		return a.web.Show(w, r, "erratum", d)
	case discuss.Proof:
		d, err := a.proof(r, t, open)
		if err != nil {
			return err
		}
		return a.web.Show(w, r, "proof", d)
	}
	d, err := a.texts(r, t, open)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "thread", d)
}

// texts makes a page of a question or a room ready. The closed answer with the id open is open.
func (a *Web) texts(r *http.Request, t discuss.Talk, open id.ID) (d talk, err error) {
	if err := a.s.Finish(r.Context(), a.view(r), []*discuss.Thread{&t.Thread}, t.Comments()...); err != nil {
		return d, err
	}
	closed, err := a.closed(r, t.Thread)
	if err != nil {
		return d, err
	}
	d = talk{Question: question{Thread: t.Thread, text: a.text(r, t.Thread.Author.ID)}, Page: t.Page, Pages: t.Pages}
	for _, s := range t.Answers {
		one := a.answer(r, t.Thread, s.Comment, closed)
		one.Open = open == one.ID
		for _, c := range s.Replies {
			one.Replies = append(one.Replies, a.answer(r, t.Thread, c, false))
		}
		d.Answers = append(d.Answers, one)
	}
	d.Question.rule(t.Thread.May)
	if d.In, err = a.in(r, t.Thread.Channel); err != nil {
		return d, err
	}
	address := t.Thread.URL()
	if t.Thread.Kind.Room() {
		address = add(address, key(r))
	}
	if t.Page > 1 {
		d.Prev = page(address, t.Page-1)
	}
	if t.Page < t.Pages {
		d.Next = page(address, t.Page+1)
	}
	if viewer(r).SignedIn() && !t.Thread.Removed && !t.Thread.Hidden && !t.Thread.Closed && (t.Thread.May == nil || t.Thread.May.Answer) {
		d.Form = &draft{Thread: t.Thread, In: d.In, Key: key(r)}
	}
	return d, a.react(r, &d)
}

// closed says that the solutions in the answers to a question are closed for the viewer.
func (a *Web) closed(r *http.Request, t discuss.Thread) (bool, error) {
	if t.About.Kind != ref.Exercise {
		return false, nil
	}
	if a.opt.Opened == nil {
		return true, nil
	}
	open, err := a.opt.Opened(r.Context(), []ref.Ref{t.About})
	return !open[t.About], err
}

func (a *Web) answer(r *http.Request, t discuss.Thread, c discuss.Comment, closed bool) answer {
	one := answer{Comment: c, text: a.text(r, c.Author.ID)}
	one.Asker = c.Author.ID != 0 && c.Author.ID == t.Author.ID
	one.Closed = closed && !one.Mine && c.Gives == discuss.Solution
	one.Error = t.Kind == discuss.Erratum
	if t.Kind.Room() {
		one.Writer, one.Asker = c.Author.ID != 0 && c.Author.ID == t.Owner, false
		one.Owner, one.Key = owns(viewer(r), t), add("", key(r))
		one.Member = one.Member && !t.Closed
		one.Report = one.Report && !t.Private
	}
	if t.Kind == discuss.Discussion {
		one.Writer, one.Asker = one.Asker, false
	}
	marks := t.Kind == discuss.Question && c.ReplyTo == 0 && one.Member
	one.rule(t.May)
	if t.Kind == discuss.Proof {
		one.Writer, one.Asker = one.Asker, false
		marks = c.Check != nil && !c.Check.Old && (c.Check.Verdict == discuss.Gap || c.Check.Verdict == discuss.Wrong)
	}
	one.Marks = marks && !c.Removed && !c.Hidden && viewer(r).SignedIn() && !one.Fixed && !t.Removed && t.Author.ID == viewer(r).User
	return one
}

// react adds the reactions to the texts of a page, and the place to come back to.
func (a *Web) react(r *http.Request, d *talk) error {
	// After a reaction the person comes back to the same place, without the message about the last form.
	u, q := *r.URL, r.URL.Query()
	q.Del("done")
	u.RawQuery = q.Encode()
	here := u.RequestURI()

	var things []ui.Thing
	rows := map[ref.Ref]*text{}
	put := func(x ref.Ref, author id.ID, place string, helps, there bool, t *text) {
		t.Back = here + place
		if there {
			rows[x] = t
			things = append(things, ui.Thing{Ref: x, Author: author, Helps: helps, Back: t.Back})
		}
	}
	asked := &d.Question
	put(ref.Of(ref.Thread, asked.ID), asked.Author.ID, "", false, asked.Kind == discuss.Question && !asked.Removed && !asked.Hidden, &asked.text)
	comment := func(c *answer) {
		put(ref.Of(ref.Comment, c.ID), c.Author.ID, "#c"+c.ID.String(), true, !c.Removed && !c.Hidden, &c.text)
	}
	for i := range d.Answers {
		comment(&d.Answers[i])
		for j := range d.Answers[i].Replies {
			comment(&d.Answers[i].Replies[j])
		}
	}
	// Only the people with the link can see a text under a shared note, and only the members can see one in a channel. The reactions do not know them.
	if a.opt.React == nil || len(things) == 0 || asked.Private || asked.Channel != 0 {
		return nil
	}
	all, err := a.opt.React(r, things)
	for x, t := range rows {
		t.Reactions = all[x]
	}
	return err
}

// find leads to the place of an answer or a reply.
func (a *Web) find(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	place, err := a.place(r, x)
	if err != nil {
		return err
	}
	return to(w, r, place)
}

// place returns the address of an answer or a reply on the page of its question. The page opens a closed answer that has the reply in it.
func (a *Web) place(r *http.Request, x id.ID, done ...string) (string, error) {
	address, n, err := a.s.Locate(r.Context(), viewer(r), x)
	if err != nil {
		return "", err
	}
	q := key(r)
	if n > 1 {
		q.Set("page", strconv.Itoa(n))
	}
	// A hidden answer has no text for other people, and its place is still there.
	c, err := a.s.Comment(r.Context(), viewer(r), x)
	if err != nil && errs.KindOf(err) != errs.NotFound {
		return "", err
	}
	t, err := a.s.Get(r.Context(), viewer(r), c.Thread)
	if err != nil && errs.KindOf(err) != errs.NotFound {
		return "", err
	}
	if (t.Kind == discuss.Erratum || t.Kind == discuss.Proof) && t.About.Kind == ref.Exercise {
		// The page has all texts of such a report or a proof in a closed part.
		q.Set("open", x.String())
	} else if c.ReplyTo != 0 {
		above, err := a.s.Comment(r.Context(), viewer(r), c.ReplyTo)
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return "", err
		}
		if above.Gives == discuss.Solution {
			q.Set("open", above.ID.String())
		}
	}
	for _, word := range done {
		q.Set("done", word)
	}
	return add(address, q) + "#c" + x.String(), nil
}

// Inspect returns a question, or an answer below the title of its question, as HTML for the page of a report. It is as its author sees it. The caller must check that the viewer is a moderator with a report about it.
func (a *Web) Inspect(r *http.Request, object ref.Ref) (template.HTML, error) {
	t, c, err := a.s.Inspect(r.Context(), a.u.Lang(r), object)
	if err != nil {
		return "", err
	}
	var more []*discuss.Comment
	if c != nil {
		more = append(more, c)
		c.Hidden = false // the message is for the author
	}
	if err := a.s.Finish(r.Context(), a.view(r), []*discuss.Thread{&t}, more...); err != nil {
		return "", err
	}
	t.Hidden = false
	d := struct {
		Question question
		Answer   *answer
	}{Question: question{Thread: t, text: text{Only: true}}}
	if c != nil {
		d.Answer = &answer{Comment: *c, text: text{Only: true}}
	}
	return a.web.Part(r, "inspect", d)
}

// history is a page with all texts of a question or a comment, the newest first.
type history struct {
	In       *forum
	Author   access.Person
	Lang     string
	Back     string
	Versions []discuss.Version
}

func (a *Web) threadHistory(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	t, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	list, err := a.s.Versions(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	return a.history(w, r, history{in, t.Author, t.Lang, t.URL(), list})
}

func (a *Web) commentHistory(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	c, err := a.s.Comment(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	list, err := a.s.CommentVersions(r.Context(), viewer(r), x)
	if err != nil {
		return err
	}
	t, err := a.s.Get(r.Context(), viewer(r), c.Thread)
	if err != nil {
		return err
	}
	in, err := a.in(r, t.Channel)
	if err != nil {
		return err
	}
	return a.history(w, r, history{in, c.Author, c.Lang, add("/comments/"+x.String(), key(r)), list})
}

func (a *Web) history(w http.ResponseWriter, r *http.Request, d history) error {
	if err := a.s.FinishVersions(r.Context(), a.view(r), d.Versions); err != nil {
		return err
	}
	slices.Reverse(d.Versions)
	return a.web.Show(w, r, "history", d)
}

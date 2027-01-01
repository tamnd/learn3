// Package postweb has the pages of posts: the timelines, a talk, and the forms.
package postweb

import (
	"cmp"
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/post"
	"github.com/tamnd/learn3/post/postapi"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed assets pages words
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// React shows the reactions below each post. Without it there are none.
	React ui.Reactor

	// Starts returns the first words of the things that posts name, as HTML with no link in it. A card shows them below the title. Without it, or for a thing that has none, a card has only the title.
	Starts func(ctx context.Context, things []ref.Ref, lang string) (map[ref.Ref]string, error)

	// Spots returns the places of things in the books. A card then has the cover of the book, and what a person understood of a section that the viewer reads later is closed. A thing that is in no book is absent.
	Spots func(r *http.Request, things []ref.Ref) (map[ref.Ref]Spot, error)

	// Want returns the buttons that put things on the list of what the viewer wants to learn, as HTML.
	Want func(r *http.Request, things []ui.Thing) (map[ref.Ref]template.HTML, error)

	// Today returns the sections that the viewer read today. The form of the feed offers them.
	Today func(ctx context.Context, v access.Viewer) ([]Read, error)

	// Begin returns the first text of a new post from another thing, as a note of the viewer. The address of the form names the thing in "from". Without it, a new post is empty.
	Begin func(r *http.Request, from string) (title, text string, err error)

	// Opened says which exercises the viewer finished. A hidden text with the solution of such an exercise is open.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)

	// Near finds things about what a member studies now. Then the feed has the timeline Near your study.
	Near func(r *http.Request, before id.ID) (Near, error)

	// Aside returns the address of the page about a channel. Without it, the page with the news of a channel has no such link.
	Aside func(channel id.ID) string

	// Others gives the questions and the articles that are between the posts. Without it, there are only posts.
	Others Others

	// Meet shows people whom the viewer can follow, when nobody but the viewer wrote something in Following. It is empty when there are none.
	Meet func(r *http.Request) (template.HTML, error)

	// Elsewhere sends new posts to the accounts of the viewer on other networks, as crosspostweb does.
	Elsewhere Elsewhere

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Elsewhere has both functions or none. Choices returns the switches for the form of a new post, as HTML with fields of the name "also". Send gets the values of the switches that are on. It is called after the post is there, so it must write its errors to the log. The person then reads that the post went nowhere else.
type Elsewhere struct {
	Choices func(r *http.Request, chosen []string) (template.HTML, error)
	Send    func(r *http.Request, post id.ID, chosen []string) error
}

// Others gives the things of other features for the timelines, the newest first. Next is the time of the last one when there are more of them, and zero at the end.
type Others func(r *http.Request, following bool, before id.ID) (list []Thing, next id.ID, err error)

// Near is a page of the timeline Near your study, the newest thing first.
type Near struct {
	Things []Thing
	Next   id.ID // the parameter "before" of the next page, or zero
}

// Thing is a post, or a thing of another feature with its HTML.
type Thing struct {
	Post  id.ID
	Other template.HTML
	Why   template.HTML // why it is there, in one line
	Order id.ID         // the id of its time, for a thing in Others
	By    id.ID         // the author, for a thing in Others
}

// Web is the feature with the pages.
type Web struct {
	s   *post.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *post.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("post", files, ui.Link{URL: "/feed", Key: "g p", Word: "feed", Icon: "feed", Order: 30, Group: "people", Writes: true}, ui.Link{URL: "/posts/new", Word: "post", Icon: "feed", Order: 82, New: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "post.web".
func (a *Web) Name() string { return "post.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /feed", a.following)
	m.Page("GET /feed/all", a.public)
	if a.opt.Near != nil {
		m.Page("GET /feed/near", a.near, httpx.Member())
	}

	m.Page("GET /news/{channel}", a.news)

	m.Page("GET /posts/new", a.newPage, httpx.Member())
	if a.s.Pictures() != nil {
		m.Page("POST /posts", a.create, httpx.Cost(3), httpx.MaxBody(post.MaxPictures*blob.MaxPicture+1<<20))
		m.Page("POST /posts/pictures", a.addPicture, httpx.Cost(3), httpx.MaxBody(blob.MaxPicture+1))
		m.Page("GET /posts/{id}/pictures/{n}", postapi.Picture(a.s), httpx.Cost(0))
	} else {
		m.Page("POST /posts", a.create, httpx.Cost(3))
	}
	m.Page("GET /posts/{id}", a.talk)
	m.Page("POST /posts/{id}/vote", a.vote)
	m.Page("GET /posts/{id}/edit", a.editPage, httpx.Member())
	m.Page("POST /posts/{id}/edit", a.edit)
	m.Page("GET /posts/{id}/delete", a.deletePage, httpx.Member())
	m.Page("POST /posts/{id}/delete", a.delete)
	m.Page("GET /posts/{id}/history", a.history)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

func (a *Web) view(r *http.Request) doc.View {
	return doc.View{Word: a.u.Word(r), Opened: a.opt.Opened}
}

// number reads an id from an address. A broken one is a page that does not exist.
func number(s string) (id.ID, error) {
	if s == "" {
		return 0, nil
	}
	x, err := id.Parse(s)
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

// item is a post as a list shows it.
type item struct {
	post.Post
	Signed bool // the viewer has an account
	Member bool // the viewer can answer
	Mine   bool
	Edits  bool          // the menu has an entry to change it
	Drops  bool          // the menu has an entry to delete it
	Report bool          // the menu has an entry to report it
	In     *place        // the channel of the post, or nil
	Inside bool          // the page is the one of the channel, so the post does not name it
	Long   bool          // the list cuts the text
	Here   bool          // the post that the address names
	Only   bool          // there are no links to reply, quote and react
	Lone   bool          // the talk around a reply is not on the page
	Seen   bool          // the first one that the viewer saw on the last visit
	Back   string        // the page and the place in it, for a form in the post
	Start  template.HTML // the first words of the thing on the card
	Spot   *Spot         // the place of the thing on the card, or nil
	Want   template.HTML // the button that puts this thing on the list of the viewer
	Closed bool          // the text is about a section that the viewer reads later, so it waits for a click
	Slim   bool          // it takes one line
	Why    template.HTML // why the post is in the timeline Near your study
	Other  template.HTML // a thing of another feature in this place. Then there is no post

	Reactions template.HTML
	Share     string // the address of the sheet for sharing, or empty
}

// A list shows about eight lines of a text. The page of the post has all of it.
const (
	shortLines = 8
	shortText  = 560
)

func (a *Web) item(r *http.Request, p post.Post) item {
	v := viewer(r)
	in, mine := v.SignedIn(), v.SignedIn() && p.Author.ID == v.User
	i := item{Post: p, Signed: in, Member: in, Mine: mine, Edits: mine, Drops: mine, Report: a.opt.Report && in && !mine}
	if p.May != nil {
		i.Member, i.Edits, i.Drops = p.May.Answer, p.May.Edit, p.May.Delete
	}
	if p.Place != nil {
		i.In = a.place(r, p.Place)
		i.Report = i.Report && i.In.Joined
	}
	return i
}

func (a *Web) items(r *http.Request, posts []post.Post) ([]item, error) {
	all := make([]*post.Post, len(posts))
	for i := range posts {
		all[i] = &posts[i]
	}
	if err := a.s.Finish(r.Context(), a.view(r), all...); err != nil {
		return nil, err
	}
	list := make([]item, len(posts))
	for i, p := range posts {
		list[i] = a.item(r, p)
		list[i].Long = utf8.RuneCountInString(p.Text) > shortText || strings.Count(p.Text, "\n") >= shortLines
	}
	if err := a.starts(r, list); err != nil {
		return nil, err
	}
	if err := a.react(r, list); err != nil {
		return nil, err
	}
	return list, a.places(r, list)
}

// starts adds the first words of the things on the cards.
func (a *Web) starts(r *http.Request, list []item) error {
	var things []ref.Ref
	for _, p := range list {
		if p.Card != nil && !slices.Contains(things, p.Card.Ref) {
			things = append(things, p.Card.Ref)
		}
	}
	if a.opt.Starts == nil || len(things) == 0 {
		return nil
	}
	all, err := a.opt.Starts(r.Context(), things, viewer(r).Lang)
	for i, p := range list {
		if p.Card != nil {
			list[i].Start = template.HTML(all[p.Card.Ref]) //nolint:gosec // the feature that has the thing makes this HTML
		}
	}
	return err
}

// react adds the reactions to the posts of a page, and the place to come back to.
func (a *Web) react(r *http.Request, list []item) error {
	var page string
	if r.Method == http.MethodGet {
		// After a reaction or a vote the person comes back to the same place, without the message about the last form.
		u, q := *r.URL, r.URL.Query()
		q.Del("done")
		u.RawQuery = q.Encode()
		page = u.RequestURI()
	}
	var things []ui.Thing
	for i, p := range list {
		if p.Removed {
			continue
		}
		back := cmp.Or(page, address(p.ID)) + "#p" + p.ID.String()
		list[i].Back, list[i].Share = back, a.u.Share(ref.Of(ref.Post, p.ID))
		if p.In != nil && !p.In.Joined {
			continue // a person who only looks at an open group does not react
		}
		things = append(things, ui.Thing{Ref: ref.Of(ref.Post, p.ID), Author: p.Author.ID, Helps: p.Root != 0, Back: back})
	}
	if a.opt.React == nil {
		return nil
	}
	all, err := a.opt.React(r, things)
	for i := range list {
		list[i].Reactions = all[ref.Of(ref.Post, list[i].ID)]
	}
	return err
}

// one returns a post that is ready for a page.
func (a *Web) one(r *http.Request, x id.ID) (*item, error) {
	p, err := a.s.Get(r.Context(), viewer(r), x)
	if err != nil {
		return nil, err
	}
	if err := a.s.Finish(r.Context(), a.view(r), &p); err != nil {
		return nil, err
	}
	i := a.item(r, p)
	return &i, nil
}

type feed struct {
	Tab    string // following, everybody or near
	Near   bool   // the feed has the tab with this name
	Posts  []item
	Before bool // this is not the first page
	Next   string
	Form   draft
	Today  []Read // the sections that the form offers
	Apart  bool   // each post is an area of its own
	Show   string // the parameter "show" of the page, which the address of the next part keeps
	Meet   template.HTML
}

func (a *Web) feed(w http.ResponseWriter, r *http.Request, following bool, list func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error)) error {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	page, err := list(r.Context(), viewer(r), before)
	if err != nil {
		return err
	}
	d := feed{Tab: "everybody", Near: a.opt.Near != nil, Before: before != 0, Form: a.blank(), Apart: true}
	if following {
		d.Tab = "following"
	}
	if err := a.offer(r, &d); err != nil {
		return err
	}
	if d.Posts, err = a.items(r, page.Posts); err != nil {
		return err
	}
	shorten(r, d.Posts)
	next := page.Next
	if a.opt.Others != nil {
		more, end, err := a.opt.Others(r, following, before)
		if err != nil {
			return err
		}
		d.Posts, next = merge(d.Posts, next, more, end)
	}
	if next != 0 {
		d.Next = next.String()
	}
	others := func(p item) bool { return p.Author.ID != viewer(r).User }
	if following && before == 0 && a.opt.Meet != nil && !slices.ContainsFunc(d.Posts, others) {
		if d.Meet, err = a.opt.Meet(r); err != nil {
			return err
		}
	}
	if following && len(d.Posts) > 0 {
		var newest id.ID
		if before == 0 {
			newest = d.Posts[0].ID
		}
		was, err := a.s.Visit(r.Context(), viewer(r).User, newest)
		if err != nil {
			return err
		}
		// When the first post is not new, nothing here is, and the page does not need the line.
		if i := slices.IndexFunc(d.Posts, func(p item) bool { return p.ID <= was }); i > 0 {
			d.Posts[i].Seen = true
		}
	}
	return a.web.Show(w, r, "feed", d)
}

// mostThings is the largest number of things on a page of a timeline.
const mostThings = 30

// merge puts the things of other features between the posts, in the order of time. Each list knows only its things from its own end, so the page ends where the first of the lists does.
func merge(posts []item, next id.ID, more []Thing, last id.ID) ([]item, id.ID) {
	for _, t := range more {
		posts = append(posts, item{Post: post.Post{ID: t.Order, Author: access.Person{ID: t.By}}, Other: t.Other, Why: t.Why})
	}
	slices.SortStableFunc(posts, func(a, b item) int { return cmp.Compare(b.ID, a.ID) })
	next = max(next, last)
	posts = slices.DeleteFunc(posts, func(p item) bool { return p.ID < next })
	if len(posts) > mostThings {
		posts = posts[:mostThings]
		next = posts[mostThings-1].ID
	}
	return posts, next
}

// offer adds the sections of today and the other networks to the form on the first page.
func (a *Web) offer(r *http.Request, d *feed) (err error) {
	if !d.Before {
		if err := a.switches(r, &d.Form); err != nil {
			return err
		}
	}
	if a.opt.Today != nil && !d.Before && viewer(r).SignedIn() {
		d.Form.Daily = true
		d.Today, err = a.opt.Today(r.Context(), viewer(r))
	}
	return err
}

// following shows the posts of the people whom a member follows. A visitor follows nobody and gets the posts for everybody.
func (a *Web) following(w http.ResponseWriter, r *http.Request) error {
	if !viewer(r).SignedIn() {
		return a.public(w, r)
	}
	return a.feed(w, r, true, a.s.Following)
}

func (a *Web) public(w http.ResponseWriter, r *http.Request) error {
	return a.feed(w, r, false, a.s.Public)
}

// near shows the posts and other things about what a member studies now.
func (a *Web) near(w http.ResponseWriter, r *http.Request) error {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	found, err := a.opt.Near(r, before)
	if err != nil {
		return err
	}
	var ids []id.ID
	for _, t := range found.Things {
		if t.Post != 0 {
			ids = append(ids, t.Post)
		}
	}
	page, err := a.s.Found(r.Context(), viewer(r), func(context.Context, access.Viewer, id.ID) ([]id.ID, id.ID, error) { return ids, 0, nil }, 0)
	if err != nil {
		return err
	}
	posts, err := a.items(r, page.Posts)
	if err != nil {
		return err
	}
	d := feed{Tab: "near", Near: true, Before: before != 0, Form: a.blank(), Apart: true}
	if err := a.offer(r, &d); err != nil {
		return err
	}
	for _, t := range found.Things {
		if t.Other != "" {
			d.Posts = append(d.Posts, item{Other: t.Other, Why: t.Why})
		} else if i := slices.IndexFunc(posts, func(p item) bool { return p.ID == t.Post }); i >= 0 {
			posts[i].Lone, posts[i].Why = true, t.Why
			d.Posts = append(d.Posts, posts[i])
		}
	}
	if found.Next != 0 {
		d.Next = found.Next.String()
	}
	return a.web.Show(w, r, "feed", d)
}

// Sentences returns what one person understood as HTML, for the page of the person. Each sentence is an area of its own. The page is at the address of the request, which can have the parameter "before".
func (a *Web) Sentences(r *http.Request, person id.ID) (template.HTML, error) {
	return a.apart(r, func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error) {
		return a.s.Sentences(ctx, v, person, before)
	})
}

// Others returns the other posts of the person, as Sentences does.
func (a *Web) Others(r *http.Request, person id.ID) (template.HTML, error) {
	return a.apart(r, func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error) {
		return a.s.Others(ctx, v, person, before)
	})
}

// Understood returns the last sentences of some people as HTML, for the page of their group. It is empty without sentences.
func (a *Web) Understood(r *http.Request, people []id.ID, n int) (template.HTML, error) {
	list, err := a.part(r, func(ctx context.Context, v access.Viewer, _ id.ID) (post.Page, error) {
		return a.s.Understood(ctx, v, people, n)
	})
	if err != nil || strings.TrimSpace(string(list)) == "" {
		return "", err
	}
	return a.web.Part(r, "understood", list)
}

// By returns the posts of some people as HTML, for the page of a list. The address of the request can have the parameter "before", as for Of.
func (a *Web) By(r *http.Request, people []id.ID) (template.HTML, error) {
	return a.part(r, func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error) {
		return a.s.By(ctx, v, people, before)
	})
}

// Found returns the posts that another feature found as HTML, for the page of a tag. The address of the request can have the parameter "before", as for Of.
func (a *Web) Found(r *http.Request, find post.Find) (template.HTML, error) {
	return a.part(r, func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error) {
		return a.s.Found(ctx, v, find, before)
	})
}

// About returns the posts about a thing as HTML, for its own page. It is the same as Found, but a post does not show the card of the page where it is.
func (a *Web) About(r *http.Request, thing ref.Ref, find post.Find) (template.HTML, error) {
	return a.part(r, func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error) {
		return a.s.Found(ctx, v, find, before)
	}, thing)
}

// Inspect returns one post as HTML for the page of a report, as its author sees it. The caller must check that the viewer is a moderator with a report about it.
func (a *Web) Inspect(r *http.Request, object ref.Ref) (template.HTML, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Post {
		return "", errs.New(errs.NotFound, "this page does not exist")
	}
	p, err := a.s.Inspect(r.Context(), a.u.Lang(r), x)
	if err != nil {
		return "", err
	}
	if err := a.s.Finish(r.Context(), a.view(r), &p); err != nil {
		return "", err
	}
	p.Hidden = false // the message is for the author
	return a.web.Part(r, "post", item{Post: p, Lone: true, Only: true})
}

// lister returns the part of a list before a post.
type lister = func(ctx context.Context, v access.Viewer, before id.ID) (post.Page, error)

func (a *Web) part(r *http.Request, list lister, here ...ref.Ref) (template.HTML, error) {
	return a.show(r, list, feed{}, here)
}

func (a *Web) apart(r *http.Request, list lister) (template.HTML, error) {
	return a.show(r, list, feed{Apart: true}, nil)
}

func (a *Web) show(r *http.Request, list lister, d feed, here []ref.Ref) (template.HTML, error) {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return "", err
	}
	page, err := list(r.Context(), viewer(r), before)
	if err != nil {
		return "", err
	}
	d.Before, d.Show = before != 0, r.URL.Query().Get("show")
	if d.Posts, err = a.items(r, page.Posts); err != nil {
		return "", err
	}
	for i := range d.Posts {
		d.Posts[i].Lone = true
		if c := d.Posts[i].Card; c != nil && slices.Contains(here, c.Ref) {
			d.Posts[i].Card = nil
		}
	}
	if page.Next != 0 {
		d.Next = page.Next.String()
	}
	return a.web.Part(r, "posts", d)
}

type talk struct {
	Title   string
	Post    item
	Replies []item
	Earlier bool
	Next    string
	Form    draft
}

// Shows returns the post for the preview of a link to the page.
func (d talk) Shows() ref.Ref { return ref.Of(ref.Post, d.Post.ID) }

func (a *Web) talk(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	from, err := number(r.URL.Query().Get("from"))
	if err != nil {
		return err
	}
	t, err := a.s.Talk(r.Context(), viewer(r), x, from)
	if err != nil {
		return err
	}
	list, err := a.items(r, append([]post.Post{t.Post}, t.Replies...))
	if err != nil {
		return err
	}
	form := a.blank()
	form.Reply = &list[0]
	for i := range list {
		p := &list[i]
		p.Long, p.Closed = false, false // the person came to read it
		p.Here = i > 0 && p.ID == x
		if p.Here && r.URL.Query().Has("reply") && p.Author.Handle != "" && !p.Removed && !p.Hidden {
			form.Reply, form.Named = p, true
		}
	}
	d := talk{Title: title(t.Post.Text), Post: list[0], Replies: list[1:], Earlier: t.Earlier, Form: form}
	if t.Next != 0 {
		d.Next = t.Next.String()
	}
	return a.web.Show(w, r, "talk", d)
}

// title is the start of a text, for the title of the window.
func title(text string) string {
	text, _, _ = strings.Cut(text, "\n")
	if r := []rune(text); len(r) > 60 {
		text = strings.TrimSpace(string(r[:59])) + "…"
	}
	return text
}

// write is the page that has only the form.
type write struct{ Form draft }

// draft is the form for a text.
type draft struct {
	Text     string
	Audience post.Audience
	Reply    *item
	Named    bool // the form says who gets the answer, because more than one person wrote on the page
	Quote    *item
	About    ref.Ref
	Kind     post.Kind
	Card     *ref.Card
	Start    template.HTML
	Spot     *Spot
	Facts    *post.Facts // of a finished chapter
	Daily    bool        // the form asks what the person understood today
	Preview  string
	In       *place   // the channel for a new post, or nil
	Also     []string // the other networks that the person chose
	Switches template.HTML

	Attach   bool // posts can have pictures here
	Pictures []attached
	Added    bool // the last request brought pictures, so the person can describe them now

	Asks bool // the post has a poll
	Poll question

	Edit    *item // the post that the form changes
	Version int
	Changed bool // somebody, perhaps the same person in another window, changed the post before
}

// switches puts the switches for other networks into the form of a new post. An answer and a post in a channel stay here.
func (a *Web) switches(r *http.Request, d *draft) (err error) {
	if d.Edit == nil && d.Reply == nil && d.In == nil && a.opt.Elsewhere.Choices != nil {
		d.Switches, err = a.opt.Elsewhere.Choices(r, d.Also)
	}
	return err
}

// blank is a form with no text.
func (a *Web) blank() draft { return draft{Attach: a.s.Pictures() != nil, Poll: blankPoll()} }

// Most is the largest number of pictures.
func (draft) Most() int { return post.MaxPictures }

// Editor describes the field.
func (d draft) Editor() ui.Editor {
	e := ui.Editor{Name: "text", Text: d.Text, Profile: "post", Max: post.MaxText, Preview: d.Preview}
	if d.Sentence() {
		e.Max = post.MaxSentence
	}
	return e
}

// Quoted is the box with the post that the text quotes.
func (d draft) Quoted() *quote {
	if d.Quote == nil {
		return nil
	}
	q := d.Quote.Post
	return &quote{&post.Quote{ID: q.ID, Author: q.Author, Text: q.Text, HTML: q.HTML, Pictures: q.Pictures, Poll: q.Poll != nil, At: q.At}}
}

// draft reads what a new post answers, quotes or is about.
func (a *Web) draft(r *http.Request, f url.Values) (d draft, err error) {
	d = a.blank()
	if d.Pictures, err = pictures(f); err != nil {
		return d, err
	}
	for name, to := range map[string]**item{"reply": &d.Reply, "quote": &d.Quote} {
		x, err := number(f.Get(name))
		if err != nil {
			return d, err
		}
		if x != 0 {
			if *to, err = a.one(r, x); err != nil {
				return d, err
			}
		}
	}
	if d.Reply == nil {
		if d.In, err = a.channel(r, f.Get("channel")); err != nil {
			return d, err
		}
	}
	if s := f.Get("about"); s != "" {
		if d.About, err = ref.Parse(s); err != nil {
			return d, errs.New(errs.NotFound, "this page does not exist")
		}
		if d.Card, err = a.s.About(r.Context(), viewer(r), d.About); err != nil {
			return d, err
		}
		about := []item{{Post: post.Post{Card: d.Card}}}
		if err := a.starts(r, about); err != nil {
			return d, err
		}
		if err := a.places(r, about); err != nil {
			return d, err
		}
		d.Start, d.Spot = about[0].Start, about[0].Spot
		if err := a.kind(r, &d, f.Get("kind")); err != nil {
			return d, err
		}
	}
	d.Text = strings.ReplaceAll(f.Get("text"), "\r\n", "\n") // a browser sends each new line as two characters
	d.Audience = post.Audience(f.Get("audience"))
	d.Also = f["also"]
	d.ask(f)
	return d, a.switches(r, &d)
}

func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.draft(r, r.URL.Query())
	if err != nil {
		return err
	}
	if from := r.URL.Query().Get("from"); from != "" && a.opt.Begin != nil {
		title, text, err := a.opt.Begin(r, from)
		if errs.KindOf(err) == errs.NotFound {
			return errs.New(errs.NotFound, "this page does not exist")
		}
		if err != nil {
			return err
		}
		d.Text = cmp.Or(text, title)
	}
	return a.web.Show(w, r, "write", write{d})
}

func (a *Web) create(w http.ResponseWriter, r *http.Request) error {
	if !viewer(r).SignedIn() {
		return errs.New(errs.SignIn, "sign in to write a post") // before the server reads large files
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.draft(r, f)
	if err != nil {
		return err
	}
	if err := a.upload(r, &d); err != nil {
		return a.web.Fail(w, r, "write", write{d}, err)
	}
	switch {
	case f.Get("do") == "preview":
		return a.preview(w, r, d)
	case d.Added || f.Has("remove") || f.Has("do"):
		return a.web.Show(w, r, "write", write{d})
	}
	n := post.Draft{Kind: d.Kind, Text: d.Text, Audience: d.Audience, About: d.About, Lang: a.u.Lang(r), Poll: d.question()}
	if d.Reply != nil {
		n.ReplyTo = d.Reply.ID
	}
	if d.Quote != nil {
		n.Quote = d.Quote.ID
	}
	if d.In != nil {
		n.Channel = d.In.ID
	}
	also := d.Switches != "" && len(d.Also) > 0
	if also && d.Audience == post.Followers {
		return a.web.Fail(w, r, "write", write{d}, errs.Field("also", "only a post to everybody can go to other networks"))
	}
	for _, p := range d.Pictures {
		n.Pictures = append(n.Pictures, post.Attach{ID: p.ID, Alt: p.Alt})
	}
	p, err := a.s.Create(r.Context(), viewer(r), n)
	switch {
	case err != nil:
		return a.web.Fail(w, r, "write", write{d}, err)
	case p.Root != 0:
		return to(w, r, address(p.ID)+"?done=reply#p"+p.ID.String())
	case d.In != nil:
		return to(w, r, d.In.URL()+"?done=post")
	}
	if also {
		if err := a.opt.Elsewhere.Send(r, p.ID, d.Also); err != nil {
			return to(w, r, "/feed?done=alone") // the post is there, so this is not an error of the form
		}
	}
	return to(w, r, "/feed?done=post")
}

// preview shows the form again with the text as a reader sees it, for a browser without a script.
func (a *Web) preview(w http.ResponseWriter, r *http.Request, d draft) (err error) {
	if d.Preview, err = a.s.Preview(r.Context(), a.view(r), d.Text); err != nil {
		return a.web.Fail(w, r, "write", write{d}, err)
	}
	return a.web.Show(w, r, "write", write{d})
}

func address(x id.ID) string { return "/posts/" + x.String() }

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// named returns the post of the address.
func (a *Web) named(r *http.Request) (*item, error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	return a.one(r, x)
}

// mine returns the post of the address when the viewer can change it.
func (a *Web) mine(r *http.Request) (*item, error) {
	p, err := a.named(r)
	switch {
	case err != nil:
		return nil, err
	case !p.Mine:
		return nil, errs.New(errs.Denied, "only the author can change a post")
	case !p.Edits:
		return nil, errs.New(errs.Denied, "you cannot post in this channel")
	}
	return p, nil
}

// dropped returns the post of the address when the viewer can delete it. In a channel, this is not only the author.
func (a *Web) dropped(r *http.Request) (*item, error) {
	p, err := a.named(r)
	if err == nil && !p.Drops {
		return nil, errs.New(errs.Denied, "only the author can change a post")
	}
	return p, err
}

// described returns the pictures of a post for the form that changes it, with the descriptions that the person wrote.
func described(p *item, alts []string) (list []attached) {
	for i, s := range p.Shown() {
		if i < len(alts) {
			s.Alt = alts[i]
		}
		list = append(list, attached{URL: s.URL, Alt: s.Alt})
	}
	return list
}

func (a *Web) editPage(w http.ResponseWriter, r *http.Request) error {
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "write", write{draft{Kind: p.Kind, Text: p.Text, Edit: p, Version: p.Version, Pictures: described(p, nil)}})
}

func (a *Web) edit(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	d := draft{Text: strings.ReplaceAll(f.Get("text"), "\r\n", "\n"), Kind: p.Kind, Edit: p, Pictures: described(p, f["alt"])}
	d.Version, _ = strconv.Atoi(f.Get("version")) // zero is an old version, and the service says so
	if f.Get("do") == "preview" {
		return a.preview(w, r, d)
	}
	if _, err := a.s.Edit(r.Context(), viewer(r), p.ID, post.Edit{Text: d.Text, Alts: f["alt"], Version: d.Version}); err != nil {
		if errs.KindOf(err) == errs.Conflict {
			// The page shows the new text above the form, so the next try is about that one.
			d.Changed, d.Version = true, p.Version
		}
		return a.web.Fail(w, r, "write", write{d}, err)
	}
	return to(w, r, address(p.ID)+"?done=edit#p"+p.ID.String())
}

func (a *Web) deletePage(w http.ResponseWriter, r *http.Request) error {
	p, err := a.dropped(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", p)
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	p, err := a.dropped(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), p.ID); err != nil {
		return err
	}
	if p.Root != 0 {
		// The first post of the talk can be away already.
		if _, err := a.s.Talk(r.Context(), viewer(r), p.Root, 0); err == nil {
			return to(w, r, address(p.Root)+"?done=delete")
		}
	}
	if p.In != nil {
		return to(w, r, p.In.URL()+"?done=delete")
	}
	return to(w, r, "/feed?done=delete")
}

type history struct {
	Post     *item
	Versions []post.Version
}

func (a *Web) history(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return err
	}
	var d history
	if d.Post, err = a.one(r, x); err != nil {
		return err
	}
	if d.Versions, err = a.s.Versions(r.Context(), viewer(r), x); err != nil {
		return err
	}
	if err := a.s.FinishVersions(r.Context(), a.view(r), d.Versions); err != nil {
		return err
	}
	slices.Reverse(d.Versions)
	return a.web.Show(w, r, "history", d)
}

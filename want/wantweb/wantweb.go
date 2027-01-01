// Package wantweb has the page Learn: what a person learns now, what they want to learn, and what they learned. It also has the button that puts a thing on their list.
package wantweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/want"
)

//go:embed assets pages words
var files embed.FS

const (
	page  = "/learn"
	few   = 50 // the things on the page. The rest is behind a link
	books = 8  // the learned books on the page
	most  = 20 // what a search finds
)

// Options connects the pages with other features.
type Options struct {
	// Cards says what the things on the list are. It is necessary.
	Cards ref.Lookup

	// Covers returns the covers of the books that things are in. It is necessary.
	Covers func(r *http.Request, things []ref.Ref) (map[ref.Ref]ui.Cover, error)

	// Learning returns the books that the viewer reads now, as HTML. It is empty when there is none.
	Learning func(r *http.Request) (template.HTML, error)

	// Paths returns the paths that the viewer goes now, as HTML. Without it, the page has no paths.
	Paths func(r *http.Request) (template.HTML, error)

	// Next returns a few books that the viewer can read now, as HTML.
	Next func(r *http.Request) (template.HTML, error)

	// Ready says how much the viewer knows of what things need. A thing that needs nothing, or that nobody knows it of, is absent.
	Ready func(ctx context.Context, things []ref.Ref) (map[ref.Ref]Ready, error)

	// Search finds things for the list by a part of their names. Without it, a person finds them in the books.
	Search func(ctx context.Context, words string, most int) ([]ref.Card, error)

	// Friends returns the people to whom the viewer perhaps sends a thing, in the order of their names. It is necessary when the service can send.
	Friends func(r *http.Request) ([]access.Person, error)

	// Books is the address of the page with all books, as "/library".
	Books string

	// Alone says that the site has one person. Then nobody has to choose who can see the shelf.
	Alone bool
}

// Ready says how much a person knows of the concepts that a thing needs.
type Ready struct {
	Known, All int

	// After is the book that has the most of the other concepts.
	After ref.Card
}

// The parts of a hundred from which the page says that a person is ready, and that they are nearly ready.
const (
	enough = 90
	nearly = 60
)

// Is says that the person can begin.
func (d Ready) Is() bool { return d.All > 0 && 100*d.Known >= enough*d.All }

// Near says that only a little is missing.
func (d Ready) Near() bool { return d.All > 0 && !d.Is() && 100*d.Known >= nearly*d.All }

// Web is the feature with the pages.
type Web struct {
	s   *want.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *want.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Cards == nil || opt.Covers == nil || s.Sends() && opt.Friends == nil {
		return nil, errs.New(errs.Internal, "wantweb: the options need Cards and Covers, and Friends when people can send things")
	}
	web, err := u.Web("want", files, ui.Link{URL: page, Key: "g l", Word: "shelf", Icon: "learn", Order: 9, Group: "learn", Member: true})
	if err != nil {
		return nil, err
	}
	return &Web{s, web, opt}, nil
}

// Name returns "want.web".
func (a *Web) Name() string { return "want.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /learn", a.shelf, httpx.Member())
	m.Page("POST /learn", a.do, httpx.Member())
	m.Page("POST /learn/readers", a.show, httpx.Member())
	m.Page("GET /learn/add", a.add, httpx.Member())
	m.Page("POST /learn/add", a.write, httpx.Member())
	m.Page("GET /learn/learned", a.learned, httpx.Member())
	if a.s.Sends() {
		m.Page("GET /learn/send", a.send, httpx.Member())
		m.Page("POST /learn/send", a.sent, httpx.Member())
	}
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// row is a thing on the list.
type row struct {
	want.Item
	Card  ref.Card
	Cover *ui.Cover
	Ready Ready
	Host  string // of an address
	Book  bool
}

type learned struct {
	want.Learned
	Card  ref.Card
	Cover ui.Cover
}

type shelfData struct {
	Learning, Paths, Next template.HTML
	Reads                 bool // the site knows what a person reads
	List                  []row
	All                   int // on the list
	Offers                []gift
	Sends                 bool
	Learned               []learned
	Books                 int // that the person learned
	Library               string
	Readers               template.HTML
}

// part calls a function of another feature that can be absent.
func part(r *http.Request, get func(r *http.Request) (template.HTML, error)) (template.HTML, error) {
	if get == nil {
		return "", nil
	}
	h, err := get(r)
	return template.HTML(strings.TrimSpace(string(h))), err //nolint:gosec // it is the HTML of the other feature
}

func (a *Web) shelf(w http.ResponseWriter, r *http.Request) error {
	d := shelfData{Library: a.opt.Books, Reads: a.opt.Learning != nil}
	var err error
	if d.Learning, err = part(r, a.opt.Learning); err != nil {
		return err
	}
	if d.Paths, err = part(r, a.opt.Paths); err != nil {
		return err
	}
	if d.Next, err = part(r, a.opt.Next); err != nil {
		return err
	}
	list, err := a.s.List(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	if d.All = len(list); d.All > few && !r.URL.Query().Has("all") {
		list = list[:few]
	}
	if d.List, err = a.rows(r, list); err != nil {
		return err
	}
	d.Sends = a.s.Sends()
	if d.Offers, err = a.offers(r); err != nil {
		return err
	}
	had, err := a.s.Learned(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	d.Books = len(had)
	if d.Readers, err = a.Readers(r, page); err != nil {
		return err
	}
	if d.Learned, err = a.covers(r, had[:min(books, len(had))]); err != nil {
		return err
	}
	return a.web.Show(w, r, "shelf", d)
}

// rows finds what the things on the list are.
func (a *Web) rows(r *http.Request, list []want.Item) ([]row, error) {
	var things []ref.Ref
	for _, i := range list {
		if !i.Object.IsZero() {
			things = append(things, i.Object)
		}
	}
	cards, err := a.opt.Cards(r.Context(), things)
	if err != nil {
		return nil, err
	}
	covers, err := a.opt.Covers(r, things)
	if err != nil {
		return nil, err
	}
	var ready map[ref.Ref]Ready
	if a.opt.Ready != nil {
		if ready, err = a.opt.Ready(r.Context(), things); err != nil {
			return nil, err
		}
	}
	out := make([]row, len(list))
	for n, i := range list {
		out[n] = row{Item: i, Card: cards[i.Object], Ready: ready[i.Object], Book: i.Object.Kind == ref.Volume}
		if c, ok := covers[i.Object]; ok {
			c.Part = 0
			out[n].Cover = &c
		}
		if u, err := url.Parse(i.Address); err == nil {
			out[n].Host = strings.TrimPrefix(u.Host, "www.")
		}
	}
	return out, nil
}

// covers finds what the learned books are. A book that is gone has no cover, so the page leaves it out.
func (a *Web) covers(r *http.Request, list []want.Learned) (out []learned, err error) {
	things := make([]ref.Ref, len(list))
	for i, x := range list {
		things[i] = x.Object
	}
	cards, err := a.opt.Cards(r.Context(), things)
	if err != nil {
		return nil, err
	}
	covers, err := a.opt.Covers(r, things)
	for _, x := range list {
		if c, ok := covers[x.Object]; ok {
			c.Part = 0
			if !x.Again {
				c.Part = 100
			}
			x.At = x.At.In(viewer(r).Location())
			out = append(out, learned{x, cards[x.Object], c})
		}
	}
	return out, err
}

func (a *Web) learned(w http.ResponseWriter, r *http.Request) error {
	had, err := a.s.Learned(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	list, err := a.covers(r, had)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "learned", list)
}

// Readers returns the button with which the viewer chooses who can see their shelf. After it, the person comes back to an address of the site. It is empty on a site of one person.
func (a *Web) Readers(r *http.Request, back string) (template.HTML, error) {
	if a.opt.Alone {
		return "", nil
	}
	who, err := a.s.Readers(r.Context(), viewer(r))
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "readers", struct {
		Who  want.Readers
		Back string
	}{who, back})
}

func (a *Web) show(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.Show(r.Context(), viewer(r), want.Readers(f.Get("who"))); err != nil {
		return err
	}
	http.Redirect(w, r, ui.Local(f.Get("back"), page), http.StatusSeeOther)
	return nil
}

// do changes the list with one button. Its value is an action and what it is for, as "first:" and an id, or "add:" and a reference.
func (a *Web) do(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.change(r, f.Get("do")); err != nil {
		return err
	}
	http.Redirect(w, r, ui.Local(f.Get("back"), page), http.StatusSeeOther)
	return nil
}

func (a *Web) change(r *http.Request, do string) error {
	ctx, v := r.Context(), viewer(r)
	action, what, _ := strings.Cut(do, ":")
	switch action {
	case "first", "last", "remove":
		item, err := id.Parse(what)
		if err != nil {
			return errs.New(errs.NotFound, "this is not on your list")
		}
		if action == "remove" {
			return a.s.Remove(ctx, v, item)
		}
		return a.s.Move(ctx, v, item, action == "first")
	}
	thing, err := ref.Parse(what)
	if err != nil {
		return errs.Wrap(errs.NotFound, err, "this address leads to nothing")
	}
	switch action {
	case "no":
		return a.s.Refuse(ctx, v, thing)
	case "add":
		_, err := a.s.Add(ctx, v, want.Draft{Object: thing})
		return err
	case "learned":
		return a.s.Learn(ctx, v, thing)
	case "again":
		return a.s.Again(ctx, v, thing)
	case "forget":
		return a.s.Forget(ctx, v, thing)
	}
	return errs.New(errs.NotFound, "this address leads to nothing")
}

// found is a result of the search.
type found struct {
	ref.Card
	Cover *ui.Cover
	In    bool // it is on the list already
}

type addData struct {
	Search         bool
	Q              string
	Found          []found
	Title, Address string
}

func (a *Web) add(w http.ResponseWriter, r *http.Request) error {
	d := addData{Search: a.opt.Search != nil, Q: strings.TrimSpace(r.URL.Query().Get("q"))}
	if len(d.Q) > want.MaxTitle {
		d.Q = ""
	}
	if d.Search && d.Q != "" {
		cards, err := a.opt.Search(r.Context(), d.Q, most)
		if err != nil {
			return err
		}
		things := make([]ref.Ref, len(cards))
		for i, c := range cards {
			things[i] = c.Ref
		}
		covers, err := a.opt.Covers(r, things)
		if err != nil {
			return err
		}
		list, err := a.s.List(r.Context(), viewer(r))
		if err != nil {
			return err
		}
		in := map[ref.Ref]bool{}
		for _, i := range list {
			in[i.Object] = true
		}
		for _, c := range cards {
			x := found{Card: c, In: in[c.Ref]}
			if cover, ok := covers[c.Ref]; ok {
				cover.Part = 0
				x.Cover = &cover
			}
			d.Found = append(d.Found, x)
		}
	}
	return a.web.Show(w, r, "add", d)
}

// write puts a thing in the words of the person on the list.
func (a *Web) write(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := addData{Search: a.opt.Search != nil, Title: f.Get("title"), Address: f.Get("address")}
	if _, err := a.s.Add(r.Context(), viewer(r), want.Draft{Title: d.Title, Address: d.Address}); err != nil {
		return a.web.Fail(w, r, "add", d, err)
	}
	http.Redirect(w, r, page+"#want", http.StatusSeeOther)
	return nil
}

type button struct {
	Thing      ref.Ref
	Item       id.ID
	Learned    time.Time
	Again      bool
	Book       bool
	Begun, End bool
	Back       string
}

// Button returns the button that puts a thing on the list of the viewer, and for a book the lines for its menu. Begun says that the viewer reads the book already, so it needs no place on the list, and end says that the page can ask whether they learned it. Both are empty for a visitor.
func (a *Web) Button(r *http.Request, thing ref.Ref, begun, end bool) (h, more template.HTML, err error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", "", nil
	}
	s, err := a.s.Of(r.Context(), v, thing)
	if err != nil {
		return "", "", err
	}
	d := button{Thing: thing, Item: s.Item, Again: s.Again, Book: thing.Kind == ref.Volume, Begun: begun, End: end, Back: r.URL.RequestURI()}
	if !s.Learned.IsZero() {
		d.Learned = s.Learned.In(v.Location())
	}
	if h, err = a.web.Part(r, "button", d); err != nil || !d.Book {
		return h, "", err
	}
	more, err = a.web.Part(r, "lines", d)
	return h, more, err
}

// Wants returns a small button for each of these things, which puts it on the list of the viewer. For a visitor there is none.
func (a *Web) Wants(r *http.Request, things []ui.Thing) (map[ref.Ref]template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() || len(things) == 0 {
		return nil, nil
	}
	list, err := a.s.List(r.Context(), v)
	if err != nil {
		return nil, err
	}
	on := map[ref.Ref]bool{}
	for _, i := range list {
		on[i.Object] = true
	}
	out := make(map[ref.Ref]template.HTML, len(things))
	for _, t := range things {
		if out[t.Ref], err = a.web.Part(r, "small", small{Thing: t.Ref, On: on[t.Ref], Back: t.Back}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type small struct {
	Thing ref.Ref
	On    bool
	Back  string
}

// Learned returns the books that the viewer learned and does not learn again.
func (a *Web) Learned(r *http.Request) (map[ref.Ref]bool, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return nil, nil
	}
	list, err := a.s.Learned(r.Context(), v)
	out := make(map[ref.Ref]bool, len(list))
	for _, x := range list {
		if !x.Again {
			out[x.Object] = true
		}
	}
	return out, err
}

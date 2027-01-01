// Package directweb has the pages around the conversations between people: the list, the requests, the form for a new one and the settings. The messages are on the pages of the chat.
package directweb

import (
	"context"
	"crypto/rand"
	"embed"
	"net/http"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/direct"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Page is the address of the list. The pages of the chat for a conversation belong to it.
const Page = "/direct"

// Options connects the pages with other features.
type Options struct {
	// Find returns the person with a handle, as account.Service.Find does. It is necessary.
	Find func(ctx context.Context, handle string) (id.ID, error)

	// Open returns the address of the page with the messages of a conversation. It is necessary.
	Open func(space id.ID) string

	// Send writes a message in a conversation. The same nonce is the same message. It is necessary.
	Send func(ctx context.Context, v access.Viewer, space id.ID, text, nonce string) error

	// Max is the number of characters in a message, for the form.
	Max int

	// Settings is the page with the other settings for the messages. Without it there is no link.
	Settings string

	// Report says that the site has the page /report, as moderateweb does.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *direct.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *direct.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Find == nil || opt.Open == nil || opt.Send == nil {
		return nil, errs.New(errs.Internal, "directweb: the options need Find, Open and Send")
	}
	a := &Web{s: s, opt: opt}
	var err error
	a.web, err = u.Web("direct", files, ui.Link{URL: Page, Word: "messages", Icon: "messages", Order: 3, Member: true, Top: true, Count: a.count, Live: direct.Kind})
	return a, err
}

func (a *Web) count(r *http.Request) (int, error) {
	n, err := a.s.Count(r.Context(), viewer(r))
	return n.New + n.Requests, err
}

// Name returns "direct.web".
func (a *Web) Name() string { return "direct.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET /direct", a.show("list"), member)
	m.Page("GET /direct/requests", a.show("requests"), member)
	m.Page("GET /direct/part", a.part, member)
	m.Page("GET /direct/new", a.newPage, member)
	m.Page("POST /direct/new", a.start, member)
	m.Page("GET /direct/settings", a.settings, member)
	m.Page("POST /direct/settings", a.set, member)
	m.Page("GET /direct/{id}", a.enter, member)
	m.Page("GET /direct/{id}/about", a.about("about"), member)
	m.Page("GET /direct/{id}/leave", a.about("leave"), member)
	m.Page("POST /direct/{id}/leave", a.leave, member)
	m.Page("POST /direct/{id}/accept", a.accept, member)
	m.Page("POST /direct/{id}/refuse", a.refuse, member)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// number reads the id in the address. A broken one is a page that does not exist.
func number(r *http.Request) (id.ID, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return 0, errs.New(errs.NotFound, "this page does not exist")
	}
	return x, nil
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// row is a conversation in one of the lists.
type row struct {
	direct.Conversation
	URL string
}

// Face is the person whose picture stands for the conversation: the one who wrote the newest message, or the first of the others.
func (x row) Face() access.Person {
	for _, p := range x.People {
		if x.Last != nil && p.ID == x.Last.Author.ID {
			return p.Person
		}
	}
	if len(x.People) > 0 {
		return x.People[0].Person
	}
	return access.Person{}
}

// With returns the people of a request besides the one who asks.
func (x row) With() string {
	from := x.Face().ID
	c := direct.Conversation{}
	for _, p := range x.People {
		if p.ID != from {
			c.People = append(c.People, p)
		}
	}
	return c.Name()
}

type listData struct {
	Asked  bool // the list of the requests
	Report bool // a request has a link to report it
	List   []row
	First  bool
	Next   id.ID
	Counts direct.Counts
}

func (a *Web) data(r *http.Request, name string) (d listData, err error) {
	before, _ := id.Parse(r.URL.Query().Get("before")) // a broken one is as none
	d.Asked, d.First = name == "requests", before == 0
	d.Report = a.opt.Report
	from := a.s.List
	if d.Asked {
		from = a.s.Requests
	}
	p, err := from(r.Context(), viewer(r), before)
	if err != nil {
		return d, err
	}
	for _, c := range p.Conversations {
		d.List = append(d.List, row{c, a.opt.Open(c.ID)})
	}
	d.Next = p.Next
	d.Counts, err = a.s.Count(r.Context(), viewer(r))
	return d, err
}

func (a *Web) show(name string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		d, err := a.data(r, name)
		if err != nil {
			return err
		}
		return a.web.Show(w, r, "list", d)
	}
}

// part writes a list without the page around it, for the script.
func (a *Web) part(w http.ResponseWriter, r *http.Request) error {
	d, err := a.data(r, r.URL.Query().Get("list"))
	if err != nil {
		return err
	}
	html, err := a.web.Part(r, "conversations", d)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err = w.Write([]byte(html))
	return err
}

type newData struct {
	To     string // user names
	Nonce  string
	Editor ui.Editor
}

func (a *Web) blank(names string) newData {
	return newData{To: names, Nonce: rand.Text(), Editor: ui.Editor{Name: "text", Profile: "message", Max: a.opt.Max}}
}

// people finds the people in the field with the user names.
func (a *Web) people(r *http.Request, names string) (out []id.ID, err error) {
	list := strings.FieldsFunc(names, func(c rune) bool { return c == ',' || c == ';' || c <= ' ' })
	for _, h := range list[:min(len(list), 2*direct.MaxPeople)] {
		x, err := a.opt.Find(r.Context(), h)
		if errs.KindOf(err) == errs.NotFound {
			return nil, errs.Field("to", "there is no person with the user name %s", h)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// newPage shows the form. For people with whom there is a conversation it leads there.
func (a *Web) newPage(w http.ResponseWriter, r *http.Request) error {
	d := a.blank(strings.Join(r.URL.Query()["to"], ", "))
	d.Editor.Text = r.URL.Query().Get("text") // the sheet for sharing gives it
	people, err := a.people(r, d.To)
	if err != nil {
		return a.web.Fail(w, r, "new", d, err)
	}
	if len(people) > 0 {
		c, err := a.s.Find(r.Context(), viewer(r), people)
		if err == nil {
			return to(w, r, direct.URL(c.ID))
		}
		if k := errs.KindOf(err); k != errs.NotFound {
			return a.web.Fail(w, r, "new", d, err)
		}
	}
	return a.web.Show(w, r, "new", d)
}

func (a *Web) start(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d := a.blank(f.Get("to"))
	d.Editor.Text = f.Get("text")
	if n := f.Get("nonce"); n != "" {
		d.Nonce = n
	}
	fail := func(err error) error { return a.web.Fail(w, r, "new", d, err) }
	if strings.TrimSpace(d.Editor.Text) == "" {
		return fail(errs.Field("text", "the message is empty")) // before a conversation is made for it
	}
	people, err := a.people(r, d.To)
	if err != nil {
		return fail(err)
	}
	c, err := a.s.Start(r.Context(), viewer(r), people)
	if err != nil {
		return fail(err)
	}
	if err := a.opt.Send(r.Context(), viewer(r), c.ID, d.Editor.Text, d.Nonce); err != nil {
		return fail(err)
	}
	return to(w, r, a.opt.Open(c.ID))
}

type settingsData struct {
	Who     direct.Who
	Choices []direct.Who
	More    string // the page with the other settings
}

func (a *Web) settings(w http.ResponseWriter, r *http.Request) error {
	who, err := a.s.Rule(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "settings", settingsData{who, a.s.Choices(), a.opt.Settings})
}

func (a *Web) set(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	who := direct.Who(f.Get("who"))
	if err := a.s.SetRule(r.Context(), viewer(r), who); err != nil {
		return a.web.Fail(w, r, "settings", settingsData{who, a.s.Choices(), a.opt.Settings}, err)
	}
	return to(w, r, "/direct/settings?done=saved")
}

func (a *Web) one(r *http.Request) (row, error) {
	x, err := number(r)
	if err != nil {
		return row{}, err
	}
	c, err := a.s.Get(r.Context(), viewer(r), x)
	return row{c, a.opt.Open(x)}, err
}

// request is the place of a request in the list.
func request(c direct.Conversation) string {
	return "/direct/requests#r" + url.PathEscape(c.ID.String())
}

// enter leads to the messages of a conversation, or to its request.
func (a *Web) enter(w http.ResponseWriter, r *http.Request) error {
	c, err := a.one(r)
	if err != nil {
		return err
	}
	if c.Request {
		return to(w, r, request(c.Conversation))
	}
	return to(w, r, c.URL)
}

// about shows the people of a conversation, or the question before somebody leaves it.
func (a *Web) about(page string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, err := a.one(r)
		if err != nil {
			return err
		}
		if c.Request {
			return to(w, r, request(c.Conversation))
		}
		return a.web.Show(w, r, page, c)
	}
}

func (a *Web) leave(w http.ResponseWriter, r *http.Request) error {
	c, err := a.one(r)
	if err != nil {
		return err
	}
	if err := a.s.Leave(r.Context(), viewer(r), c.ID); err != nil {
		return err
	}
	if c.Pair {
		return to(w, r, "/direct?done=deleted")
	}
	return to(w, r, "/direct?done=left")
}

func (a *Web) accept(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Accept(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, a.opt.Open(x))
}

func (a *Web) refuse(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	if err := a.s.Refuse(r.Context(), viewer(r), x); err != nil {
		return err
	}
	return to(w, r, "/direct/requests?done=refused")
}

// Package crosspostweb has the page where a person connects their accounts on other networks, and the switches for the form of a new post.
package crosspostweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/crosspost"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Page is the page with the accounts. Back is the address for crosspost.Options.Back.
const (
	Page = "/settings/networks"
	Back = Page + "/mastodon/back"
)

// Options connects the page with other features.
type Options struct {
	// Cards shows the posts that went out. It is necessary.
	Cards ref.Lookup

	// Mastodon returns the name of a person there, as @kim@example.social, when their page shows it. The form then begins with it.
	Mastodon func(ctx context.Context, person id.ID) (string, error)
}

// Web is the feature with the page.
type Web struct {
	s   *crosspost.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the page.
func New(s *crosspost.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("crosspost", files)
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "crosspost.web".
func (a *Web) Name() string { return "crosspost.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET "+Page, a.page, member)
	m.Page("POST "+Page+"/bluesky", a.bluesky, member)
	m.Page("POST "+Page+"/mastodon", a.mastodon, member)
	m.Page("GET "+Back, a.back, member)
	m.Page("POST "+Page+"/{network}/delete", a.remove, member)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

// form is what the person wrote, without the password.
type form struct {
	At     crosspost.Network // the form with the error
	Name   string
	Server string
}

type line struct {
	crosspost.Sent
	Card ref.Card // empty when the person deleted it here
}

type data struct {
	form
	Site     string
	Accounts []crosspost.Account
	Bluesky  bool // the person has an account of this network here
	Mastodon bool
	Sent     []line
}

func (a *Web) data(r *http.Request, f form) (d data, err error) {
	ctx, v := r.Context(), viewer(r)
	d = data{form: f, Site: a.u.Site()}
	if d.Accounts, err = a.s.Accounts(ctx, v); err != nil {
		return d, err
	}
	for _, x := range d.Accounts {
		if x.Problem == "" {
			d.Bluesky = d.Bluesky || x.Network == crosspost.Bluesky
			d.Mastodon = d.Mastodon || x.Network == crosspost.Mastodon
		}
	}
	if f.At == "" && !d.Mastodon && a.opt.Mastodon != nil {
		if d.Server, err = a.opt.Mastodon(ctx, v.User); err != nil {
			return d, err
		}
	}
	sent, err := a.s.Sent(ctx, v)
	if err != nil {
		return d, err
	}
	things := make([]ref.Ref, 0, len(sent))
	for _, x := range sent {
		things = append(things, x.Thing)
	}
	cards, err := a.opt.Cards(ctx, things)
	for _, x := range sent {
		d.Sent = append(d.Sent, line{x, cards[x.Thing]})
	}
	return d, err
}

func (a *Web) page(w http.ResponseWriter, r *http.Request) error {
	d, err := a.data(r, form{})
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "networks", d)
}

// again shows the page with an error and with what the person wrote.
func (a *Web) again(w http.ResponseWriter, r *http.Request, f form, why error) error {
	d, err := a.data(r, f)
	if err != nil {
		return err
	}
	return a.web.Fail(w, r, "networks", d, why)
}

func done(w http.ResponseWriter, r *http.Request, what string) error {
	http.Redirect(w, r, Page+"?done="+what, http.StatusSeeOther)
	return nil
}

func (a *Web) bluesky(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	in := crosspost.Login{Name: f.Get("name"), Password: f.Get("password"), Server: f.Get("server")}
	if err := a.s.AddBluesky(r.Context(), viewer(r), in); err != nil {
		return a.again(w, r, form{crosspost.Bluesky, in.Name, in.Server}, err)
	}
	return done(w, r, "added")
}

type allow struct{ Site, Server, Address string }

// mastodon shows a page with a link to the server of the person. A form of this site cannot lead to another one, because the browser does not permit it.
func (a *Web) mastodon(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	address, server, err := a.s.Begin(r.Context(), viewer(r), f.Get("server"))
	if err != nil {
		return a.again(w, r, form{At: crosspost.Mastodon, Server: f.Get("server")}, err)
	}
	return a.web.Show(w, r, "allow", allow{a.u.Site(), server, address})
}

// back takes the person who comes from their server.
func (a *Web) back(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if q.Get("error") != "" {
		return done(w, r, "no")
	}
	if err := a.s.Finish(r.Context(), viewer(r), q.Get("state"), q.Get("code")); err != nil {
		return a.again(w, r, form{}, err)
	}
	return done(w, r, "added")
}

func (a *Web) remove(w http.ResponseWriter, r *http.Request) error {
	n := crosspost.Network(r.PathValue("network"))
	if !slices.Contains(crosspost.Networks(), n) {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	if err := a.s.Remove(r.Context(), viewer(r), n); err != nil {
		return err
	}
	return done(w, r, "removed")
}

type choice struct {
	crosspost.Account
	On bool
}

// Choices returns a switch for each account of the viewer, as HTML for the form of a new post. The fields have the name "also". It is empty for a person without an account on another network.
func (a *Web) Choices(r *http.Request, chosen []string) (template.HTML, error) {
	if !viewer(r).SignedIn() {
		return "", nil
	}
	list, err := a.s.Accounts(r.Context(), viewer(r))
	if err != nil || len(list) == 0 {
		return "", err
	}
	out := make([]choice, 0, len(list))
	for _, x := range list {
		out = append(out, choice{x, slices.Contains(chosen, string(x.Network))})
	}
	return a.web.Part(r, "choices", out)
}

// Send sends a post of the viewer to the networks that Choices gave.
func (a *Web) Send(r *http.Request, post id.ID, chosen []string) error {
	to := make([]crosspost.Network, 0, len(chosen))
	for _, x := range chosen {
		to = append(to, crosspost.Network(x))
	}
	return a.s.Send(r.Context(), viewer(r), ref.Of("post", post), to)
}

// Package tagweb has the pages of tags: the ones that people used last, with the concepts of the books, and one page for each free tag. A concept has its page in the library.
package tagweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Options connects the pages with other features.
type Options struct {
	// Texts returns the things with a tag as HTML. The address of the request can have the parameters "before" and "show". It is necessary.
	Texts func(r *http.Request, tag ref.Ref) (template.HTML, error)

	// Concepts returns the concepts of the books that have the name of a tag, in any language. The page of the tag shows the way to them. Without it, there is no such way.
	Concepts func(ctx context.Context, name string) ([]ref.Card, error)

	// Write is the address of the form for a new post, as "/posts/new". The page adds the parameter "text" with the tag. Without it, there is no button.
	Write string

	// Follow says that the site tells the followers of a tag about new texts. Without it, there is no button.
	Follow bool
}

// Web is the feature with the pages.
type Web struct {
	s   *tag.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *tag.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Texts == nil {
		return nil, errs.New(errs.Internal, "tagweb: the options need Texts")
	}
	web, err := u.Web("tag", files, ui.Link{URL: "/tags", Word: "tags", Icon: "tags", Order: 2, Top: true, Group: "find"})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "tag.web".
func (a *Web) Name() string { return "tag.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /tags", a.tags)
	m.Page("GET /tags/{tag}", a.tag)
	if a.opt.Follow {
		m.Page("POST /tags/follow", a.follow)
	}
}

// Button returns the button to follow a tag or a concept, as HTML for its page. It is empty for a visitor.
func (a *Web) Button(r *http.Request, x ref.Ref) (template.HTML, error) {
	v := access.From(r.Context())
	if !a.opt.Follow || !v.SignedIn() {
		return "", nil
	}
	on, err := a.s.Follows(r.Context(), v, x)
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "follow", struct {
		Ref  ref.Ref
		On   bool
		Back string
	}{x, on, r.URL.Path})
}

func (a *Web) follow(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	x, err := ref.Parse(f.Get("ref"))
	if err != nil {
		return errs.New(errs.NotFound, "there is no such tag and no such concept")
	}
	do := a.s.Follow
	if f.Get("follow") == "no" {
		do = a.s.Unfollow
	}
	if err := do(r.Context(), access.From(r.Context()), x); err != nil {
		return err
	}
	http.Redirect(w, r, ui.Local(f.Get("back"), "/tags"), http.StatusSeeOther)
	return nil
}

func (a *Web) tags(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), access.From(r.Context())
	v.Lang = a.u.Lang(r)
	var d tagsData
	var err error
	if d.Tags, err = a.s.Recent(ctx, v); err != nil {
		return err
	}
	if d.Concepts, err = a.s.Concepts(ctx, v); err != nil {
		return err
	}
	if a.opt.Follow && v.SignedIn() {
		if d.Follows, err = a.s.Following(ctx, v); err != nil {
			return err
		}
	}
	return a.web.Show(w, r, "tags", d)
}

type tagsData struct {
	Follows  []ref.Card
	Tags     []tag.Tag
	Concepts []tag.Concept
}

type tagData struct {
	Tag      string
	Write    string
	Follow   template.HTML
	Concepts []ref.Card // the ones with this name
	Texts    template.HTML
	Before   bool // this is not the first page
}

func (a *Web) tag(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("tag")
	t, err := tag.Read(name)
	if err != nil {
		return err
	}
	if t.Key != name {
		http.Redirect(w, r, "/tags/"+url.PathEscape(t.Key), http.StatusMovedPermanently)
		return nil
	}
	d := tagData{Tag: t.Key, Before: r.URL.Query().Has("before")}
	if a.opt.Concepts != nil && !d.Before {
		if d.Concepts, err = a.opt.Concepts(r.Context(), t.Key); err != nil {
			return err
		}
	}
	if d.Texts, err = a.opt.Texts(r, t); err != nil {
		return err
	}
	d.Texts = template.HTML(strings.TrimSpace(string(d.Texts))) //nolint:gosec // it is the HTML of the other feature
	if d.Follow, err = a.Button(r, t); err != nil {
		return err
	}
	if a.opt.Write != "" {
		d.Write = a.opt.Write + "?text=" + url.QueryEscape("#"+t.Key+" ")
	}
	return a.web.Show(w, r, "tag", d)
}

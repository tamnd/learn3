// Package tagweb has the pages of free tags.
package tagweb

import (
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
	// Posts returns the things with a tag as HTML. The address of the request can have the parameter "before". It is necessary.
	Posts func(r *http.Request, tag ref.Ref) (template.HTML, error)

	// Write is the address of the form for a new post, as "/posts/new". The page adds the parameter "text" with the tag. Without it, there is no button.
	Write string
}

// Web is the feature with the pages.
type Web struct {
	s   *tag.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *tag.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Posts == nil {
		return nil, errs.New(errs.Internal, "tagweb: the options need Posts")
	}
	web, err := u.Web("tag", files, ui.Link{URL: "/tags", Word: "tags", Icon: "tags", Order: 20})
	if err != nil {
		return nil, err
	}
	return &Web{s, web, opt}, nil
}

// Name returns "tag.web".
func (a *Web) Name() string { return "tag.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /tags", a.tags)
	m.Page("GET /tags/{tag}", a.tag)
}

func (a *Web) tags(w http.ResponseWriter, r *http.Request) error {
	list, err := a.s.Recent(r.Context(), access.From(r.Context()))
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "tags", list)
}

type tagData struct {
	Tag    string
	Write  string
	Posts  template.HTML
	Before bool // this is not the first page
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
	if d.Posts, err = a.opt.Posts(r, t); err != nil {
		return err
	}
	d.Posts = template.HTML(strings.TrimSpace(string(d.Posts))) //nolint:gosec // it is the HTML of the other feature
	if a.opt.Write != "" {
		d.Write = a.opt.Write + "?text=" + url.QueryEscape("#"+t.Key+" ")
	}
	return a.web.Show(w, r, "tag", d)
}

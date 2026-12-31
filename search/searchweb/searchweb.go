// Package searchweb has the page of the search.
package searchweb

import (
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/search"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Web is the feature with the page.
type Web struct {
	s   *search.Service
	u   *ui.UI
	web *ui.Web
}

// New reads the files of the page.
func New(s *search.Service, u *ui.UI) (*Web, error) {
	web, err := u.Web("search", files, ui.Link{URL: "/search", Key: "/", Word: "search", Icon: "search", Order: 1, Top: true, Group: "find"})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web}, nil
}

// Name returns "search.web".
func (a *Web) Name() string { return "search.web" }

// Routes adds the page.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /search", a.search, httpx.Cost(3))
}

type data struct {
	Q     string
	In    search.Group
	Books bool // the site has books
	Match search.Match
	Parts []part
	Page  int
	Next  string // the address of the next page of one part

	Filling bool // the index does not have all books yet
}

type part struct {
	Group search.Group
	Hits  []hit
	More  string // the address with all results of the part
}

type hit struct {
	search.Hit
	Name string // the title of the thing. A post has none, so there it is the name of the person
	Text template.HTML
}

func (a *Web) search(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	d := data{Q: strings.TrimSpace(q.Get("q")), In: search.Group(q.Get("in")), Page: 1, Books: a.s.HasBooks()}
	if s := q.Get("page"); s != "" {
		var err error
		if d.Page, err = strconv.Atoi(s); err != nil || d.Page < 1 {
			return errs.New(errs.NotFound, "there is no such page")
		}
	}
	v := access.From(r.Context())
	v.Lang = a.u.Lang(r)
	found, err := a.s.Search(r.Context(), v, search.Query{Words: d.Q, In: d.In, Page: d.Page})
	if err != nil {
		return err
	}
	d.Match, d.Filling = found.Match, found.Filling
	to := func(in search.Group, page int) string {
		q := url.Values{"q": {d.Q}, "in": {string(in)}}
		if page > 1 {
			q.Set("page", strconv.Itoa(page))
		}
		return "/search?" + q.Encode()
	}
	for _, p := range found.Parts {
		one := part{Group: p.Group}
		for _, h := range p.Hits {
			name := h.Heading()
			if h.Ref.Kind == ref.Post && h.Author != nil {
				name = h.Author.Name
			}
			one.Hits = append(one.Hits, hit{h, name, template.HTML(h.HTML)}) //nolint:gosec // the service made it, with the words of the text escaped
		}
		if p.More && p.Group != search.Names {
			if d.In == "" {
				one.More = to(p.Group, 1)
			} else {
				d.Next = to(d.In, d.Page+1)
			}
		}
		d.Parts = append(d.Parts, one)
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	return a.web.Show(w, r, "search", d)
}

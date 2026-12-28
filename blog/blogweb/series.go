package blogweb

import (
	"net/http"
	"slices"
	"strings"

	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// set is a series for its readers.
type set struct {
	blog.Series
	Mine    bool
	Address string // with the name of the site
	Feed    string
}

// series shows the series with the address of the request.
func (a *Web) series(w http.ResponseWriter, r *http.Request, handle string) error {
	x, err := a.s.NamedSeries(r.Context(), viewer(r), handle, r.PathValue("slug"))
	if errs.KindOf(err) == errs.NotFound {
		return missing()
	}
	if err != nil {
		return err
	}
	if !here(r, x.URL) {
		return moved(w, r, x.URL)
	}
	all := make([]*blog.Article, len(x.Articles))
	for i := range x.Articles {
		all[i] = &x.Articles[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return err
	}
	return a.web.Show(w, r, "series", set{x, viewer(r).User == x.Author.ID, httpx.Site(r, a.opt.URL) + x.URL, "/articles/" + atomFile + "?series=" + x.ID.String()})
}

func (a *Web) arrangement(r *http.Request) (blog.Arrangement, error) {
	x, err := number(r.PathValue("id"))
	if err != nil {
		return blog.Arrangement{}, err
	}
	d, err := a.s.Arrangement(r.Context(), viewer(r), x)
	if err != nil {
		return d, err
	}
	all := make([]*blog.Draft, len(d.Articles))
	for i := range d.Articles {
		all[i] = &d.Articles[i]
	}
	return d, a.s.FinishDrafts(r.Context(), viewer(r), a.view(r), all...)
}

func (a *Web) arrangePage(w http.ResponseWriter, r *http.Request) error {
	d, err := a.arrangement(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "arrange", d)
}

// arrange saves the names, and then the button moves one article. The order comes from the server, so an old page cannot lose an article.
func (a *Web) arrange(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	d, err := a.arrangement(r)
	if err != nil {
		return err
	}
	c := blog.SeriesChange{Title: new(f.Get("title")), Summary: new(lines(f, "summary"))}
	do, which, _ := strings.Cut(f.Get("do"), ":")
	x, err := number(which)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(d.Articles, func(p blog.Draft) bool { return p.ID == x }); i >= 0 {
		list := make([]id.ID, len(d.Articles))
		for i, p := range d.Articles {
			list[i] = p.ID
		}
		switch {
		case do == "up" && i > 0:
			list[i-1], list[i] = list[i], list[i-1]
		case do == "down" && i+1 < len(list):
			list[i+1], list[i] = list[i], list[i+1]
		case do == "out":
			list = slices.Delete(list, i, i+1)
		}
		c.Articles = &list
	}
	done, err := a.s.Arrange(r.Context(), viewer(r), d.ID, c)
	if err != nil {
		d.Title, d.Summary = *c.Title, *c.Summary
		return a.web.Fail(w, r, "arrange", d, err)
	}
	if done.ID == 0 {
		return to(w, r, "/articles/mine")
	}
	return to(w, r, "/series/"+done.ID.String())
}

package blogweb

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// list is a page or a part of a page with public articles.
type list struct {
	Tab      string
	By       *access.Person // the page has only the articles of this person
	About    *ref.Card      // or the ones that explain this concept
	Articles []blog.Article
	Before   bool   // this is not the first page
	More     string // the address of the next page
	All      string // the address of the page with all of them, for a part that has only the first ones
	Feed     string // the address of the feed
}

// find is one of the lists of the service.
type find func(before id.ID) (blog.List, error)

func (a *Web) fill(r *http.Request, d *list, f find) error {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	l, err := f(before)
	if err != nil {
		return err
	}
	all := make([]*blog.Article, len(l.Articles))
	for i := range l.Articles {
		all[i] = &l.Articles[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return err
	}
	d.Articles, d.Before, d.More = l.Articles, before != 0, older(r, l.Next)
	return nil
}

// older is the address of the next page. The other parameters of this page stay.
func older(r *http.Request, next id.ID) string {
	if next == 0 {
		return ""
	}
	q := r.URL.Query()
	q.Del("done")
	q.Set("before", next.String())
	return "?" + q.Encode()
}

func (a *Web) all(w http.ResponseWriter, r *http.Request) error {
	ctx, v, q := r.Context(), viewer(r), r.URL.Query()
	d := list{Tab: "all", Feed: "/articles/" + atomFile}
	f := func(before id.ID) (blog.List, error) { return a.s.All(ctx, v, before) }
	switch by, about := q.Get("by"), q.Get("about"); {
	case by != "":
		p, err := a.s.Writer(ctx, by)
		if err != nil {
			return err
		}
		d.By, d.Feed = &p, feedOf(p.Handle)
		f = func(before id.ID) (blog.List, error) { return a.s.By(ctx, v, p.ID, before) }
	case about != "":
		thing, err := ref.Parse(about)
		if err != nil {
			return missing()
		}
		cards, err := a.s.Concepts(ctx, v, []ref.Ref{thing})
		if err != nil {
			return err
		}
		if len(cards) == 0 {
			return missing()
		}
		d.About, d.Feed = &cards[0], feedAbout(thing)
		f = func(before id.ID) (blog.List, error) { return a.s.About(ctx, v, thing, before) }
	}
	if err := a.fill(r, &d, f); err != nil {
		return err
	}
	return a.web.Show(w, r, "articles", d)
}

func (a *Web) followed(w http.ResponseWriter, r *http.Request) error {
	d := list{Tab: "followed"}
	err := a.fill(r, &d, func(before id.ID) (blog.List, error) { return a.s.Followed(r.Context(), viewer(r), before) })
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "articles", d)
}

func (a *Web) mine(w http.ResponseWriter, r *http.Request) error {
	before, err := number(r.URL.Query().Get("before"))
	if err != nil {
		return err
	}
	l, err := a.s.Mine(r.Context(), viewer(r), before)
	if err != nil {
		return err
	}
	all := make([]*blog.Draft, len(l.Drafts))
	for i := range l.Drafts {
		all[i] = &l.Drafts[i]
	}
	if err := a.s.FinishDrafts(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return err
	}
	return a.web.Show(w, r, "mine", struct {
		Drafts []blog.Draft
		Before bool
		More   string
	}{l.Drafts, before != 0, older(r, l.Next)})
}

// Of returns the public articles of a person as HTML, for the page of the person. It is empty when there are none. The address of the request can have the parameter "before".
func (a *Web) Of(r *http.Request, person id.ID) (template.HTML, error) {
	var d list
	err := a.fill(r, &d, func(before id.ID) (blog.List, error) { return a.s.By(r.Context(), viewer(r), person, before) })
	if err != nil || len(d.Articles) == 0 {
		return "", err
	}
	d.Feed = feedOf(d.Articles[0].Author.Handle)
	return a.web.Part(r, "list", d)
}

// Tagged returns the public articles with a tag as HTML, as Of does.
func (a *Web) Tagged(r *http.Request, tag ref.Ref) (template.HTML, error) {
	var d list
	err := a.fill(r, &d, func(before id.ID) (blog.List, error) { return a.s.About(r.Context(), viewer(r), tag, before) })
	if err != nil || len(d.Articles) == 0 {
		return "", err
	}
	d.Feed = feedAbout(tag)
	return a.web.Part(r, "list", d)
}

// Some returns the public articles among some ids as HTML, each one alone, for a list with things of other features.
func (a *Web) Some(r *http.Request, articles []id.ID) (map[id.ID]template.HTML, error) {
	list, err := a.s.Some(r.Context(), viewer(r), articles)
	if err != nil {
		return nil, err
	}
	return a.Each(r, list)
}

// Each returns the articles of a list as HTML, each one alone.
func (a *Web) Each(r *http.Request, list []blog.Article) (map[id.ID]template.HTML, error) {
	all := make([]*blog.Article, len(list))
	for i := range list {
		all[i] = &list[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return nil, err
	}
	out := map[id.ID]template.HTML{}
	for _, x := range list {
		var err error
		if out[x.ID], err = a.web.Part(r, "single", x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// some is the number of articles on the page of a concept.
const some = 5

// About returns a section with the newest articles that explain a concept, for the page of the concept. It is empty when there are none.
func (a *Web) About(r *http.Request, thing ref.Ref) (template.HTML, error) {
	l, err := a.s.About(r.Context(), viewer(r), thing, 0)
	if err != nil || len(l.Articles) == 0 {
		return "", err
	}
	d := list{Articles: l.Articles}
	if len(l.Articles) > some {
		d.Articles, d.All = l.Articles[:some], "/articles?about="+url.QueryEscape(thing.String())
	}
	all := make([]*blog.Article, len(d.Articles))
	for i := range d.Articles {
		all[i] = &d.Articles[i]
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), all...); err != nil {
		return "", err
	}
	return a.web.Part(r, "section", d)
}

// Inspect returns one article as HTML for the page of a report, as readers saw it. The caller must check that the viewer is a moderator with a report about it.
func (a *Web) Inspect(r *http.Request, object ref.Ref) (template.HTML, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Article {
		return "", missing()
	}
	p, err := a.s.Inspect(r.Context(), a.u.Lang(r), x)
	if err != nil {
		return "", err
	}
	if err := a.s.Finish(r.Context(), viewer(r), a.view(r), &p); err != nil {
		return "", err
	}
	return a.web.Part(r, "inspect", p)
}

// page is an article for its readers.
type page struct {
	blog.Article
	Mine      bool
	Report    bool
	Write     string // the address of the form for a post about it
	Shelve    string // the address of the form that puts it on the shelf of a group
	Concepts  []ref.Card
	Reactions template.HTML

	Address string // with the name of the site
	Words   string // what other sites show below the title
	Facts   map[string]any

	Comments template.HTML
}

// Shows returns the article for the preview of a link to the page.
func (d page) Shows() ref.Ref { return ref.Of(ref.Article, d.ID) }

// Named is the name of a language in that language.
func (page) Named(lang string) string { return named(lang) }

// Feed is the address of the feed with all articles of the author.
func (p page) Feed() string { return feedOf(p.Author.Handle) }

// Host is the address of the site.
func (p page) Host() string { return strings.TrimSuffix(p.Address, p.URL) }

// Main is the address that search engines keep.
func (p page) Main() string { return cmp.Or(p.Canonical, p.Address) }

func (a *Web) article(w http.ResponseWriter, r *http.Request) error {
	handle := r.PathValue("handle")
	if len(handle) < 2 || handle[0] != '@' {
		return missing()
	}
	if name := r.PathValue("slug"); name == atomFile || name == jsonFile { // no article has a dot in its address
		return a.personFeed(w, r, handle[1:])
	}
	ctx, v := r.Context(), viewer(r)
	x, err := a.s.Named(ctx, v, handle[1:], r.PathValue("slug"))
	if errs.KindOf(err) == errs.NotFound {
		return a.series(w, r, handle[1:])
	}
	if err != nil {
		return err
	}
	if !here(r, x.URL) {
		return moved(w, r, x.URL)
	}
	if err := a.s.Finish(ctx, v, a.view(r), &x); err != nil {
		return err
	}
	d := page{Article: x, Mine: v.SignedIn() && v.User == x.Author.ID, Address: httpx.Site(r, a.opt.URL) + x.URL, Words: cmp.Or(x.Summary, first(x.Text))}
	d.Report = a.opt.Report && v.SignedIn() && !d.Mine
	if a.opt.Shelve != nil && v.SignedIn() {
		d.Shelve = a.opt.Shelve(ref.Of(ref.Article, x.ID))
	}
	if a.opt.Write != "" && v.SignedIn() {
		d.Write = a.opt.Write + "?about=" + url.QueryEscape(ref.Of(ref.Article, x.ID).String())
	}
	if d.Concepts, err = a.s.Concepts(ctx, v, x.About); err != nil {
		return err
	}
	if a.opt.React != nil {
		thing := ui.Thing{Ref: ref.Of(ref.Article, x.ID), Author: x.Author.ID, Helps: true, Back: x.URL}
		all, err := a.opt.React(r, []ui.Thing{thing})
		if err != nil {
			return err
		}
		d.Reactions = all[thing.Ref]
	}
	if a.opt.Comments != nil {
		if d.Comments, err = a.opt.Comments(r, ref.Of(ref.Article, x.ID)); err != nil {
			return err
		}
	}
	d.Facts = facts(d)
	return a.web.Show(w, r, "article", d)
}

// here says that the request has this address. The request has it as plain text, as /@kim/một.
func here(r *http.Request, address string) bool {
	plain, err := url.PathUnescape(address)
	return err != nil || plain == r.URL.Path
}

// moved leads from an old address to the one of now.
func moved(w http.ResponseWriter, r *http.Request, address string) error {
	// The author can take the old address for another text, so a browser must ask each time.
	w.Header().Set("Cache-Control", "no-cache")
	http.Redirect(w, r, address, http.StatusMovedPermanently)
	return nil
}

// first returns the first words of a text without its marks.
func first(text string) string {
	const most = 200
	d, _ := doc.Parse(text, doc.Page)
	s := d.Text()
	if r := []rune(s); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return s
}

// facts are the data for search engines, in the words of schema.org.
func facts(p page) map[string]any {
	f := map[string]any{
		"@context": "https://schema.org", "@type": "Article", "headline": p.Title, "description": p.Words, "inLanguage": p.Lang, "url": p.Address, "mainEntityOfPage": p.Main(),
		"datePublished": p.Published, "author": map[string]any{"@type": "Person", "name": p.Author.Name},
	}
	if !p.Edited.IsZero() {
		f["dateModified"] = p.Edited
	}
	if u := p.Licence.URL(); u != "" {
		f["license"] = u
	}
	return f
}

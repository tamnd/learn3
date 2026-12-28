// Package reviewweb has the pages with the cards of a person, and the parts of the pages of books that make cards.
package reviewweb

import (
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

const (
	atOnce    = 20 // cards on one page. The next ones come with the next page
	mostOffer = 5  // cards that the end of a section offers
)

// Options connects the pages with other features.
type Options struct {
	// Questions returns the things in a section that can be cards, the best ones first. Without it, the end of a section offers nothing.
	Questions func(r *http.Request, section ref.Ref) ([]ref.Ref, error)

	// Reader is the name of a style sheet for the texts of books, as "reader.css". It can be empty.
	Reader string
}

// Web is the feature with the pages.
type Web struct {
	s   *review.Service
	ui  *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *review.Service, u *ui.UI, opt Options) (*Web, error) {
	web, err := u.Web("review", files, ui.Link{URL: "/review", Word: "cards", Icon: "cards", Order: 14, Member: true, Group: "study"})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "review.web".
func (a *Web) Name() string { return "review.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /review", a.session, httpx.Member())
	m.Page("POST /review", a.answer, httpx.Member())
	m.Page("POST /review/undo", a.undo, httpx.Member())
	m.Page("GET /review/cards", a.list, httpx.Member())
	m.Page("POST /review/cards", a.add, httpx.Member())
	m.Page("POST /review/cards/{id}/delete", a.remove, httpx.Member())
	m.Page("POST /review/settings", a.settings, httpx.Member())
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

type card struct {
	review.Card
	Title string
	URL   string
	Lang  string
	Front template.HTML
	Back  template.HTML
}

func show(c review.Card, f review.Face) card {
	return card{c, f.Title, f.URL, f.Lang, template.HTML(f.Front), template.HTML(f.Back)} //nolint:gosec // the library and doc make this HTML
}

func (a *Web) cards(r *http.Request, list []review.Card) ([]card, error) {
	faces, err := a.s.Faces(r.Context(), viewer(r), doc.View{Word: a.ui.Word(r)}, list...)
	out := make([]card, 0, len(list))
	for _, c := range list {
		if f, ok := faces[c.ID]; ok {
			out = append(out, show(c, f))
		}
	}
	return out, err
}

type sessionData struct {
	review.Plan
	Cards  []card
	All    int // the cards in the plan
	More   bool
	None   bool // the person has no cards at all
	Zone   string
	Person id.ID
	Reader string
}

func (a *Web) session(w http.ResponseWriter, r *http.Request) error {
	ctx, v, q := r.Context(), viewer(r), r.URL.Query()
	d := sessionData{More: q.Has("more"), Person: v.User, Reader: a.opt.Reader}
	var err error
	if d.Plan, err = a.s.Plan(ctx, v, d.More); err != nil {
		return err
	}
	list := d.Plan.Cards
	if x, err := id.Parse(q.Get("card")); err == nil {
		// After an undo, the same card comes first.
		first, err := a.s.Get(ctx, v, x)
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return err
		}
		if err == nil {
			rest := list
			list = []review.Card{first}
			for _, c := range rest {
				if c.ID != x {
					list = append(list, c)
				}
			}
		}
	}
	d.All = len(list)
	if d.Cards, err = a.cards(r, list[:min(len(list), atOnce)]); err != nil {
		return err
	}
	set, err := a.s.Settings(ctx, v)
	if err != nil {
		return err
	}
	d.Zone = set.Zone
	if d.All == 0 && d.Rest == 0 && d.Next.IsZero() {
		all, err := a.s.List(ctx, v, 0)
		if err != nil {
			return err
		}
		d.None = len(all.Cards) == 0
	}
	return a.web.Show(w, r, "review", d)
}

// answer takes one answer from a form, or many from the script. Then each of the fields is there once for each answer.
func (a *Web) answer(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	field := func(name string, i int) string {
		if list := f[name]; i < len(list) {
			return list[i]
		}
		return ""
	}
	answers := make([]review.Answer, len(f["card"]))
	for i := range answers {
		x := &answers[i]
		if x.Card, err = id.Parse(field("card", i)); err != nil {
			return errs.New(errs.NotFound, "this page does not exist")
		}
		if x.Grade, err = review.ReadGrade(field("grade", i)); err != nil {
			return err
		}
		x.Count, _ = strconv.Atoi(field("count", i))
		x.Took, _ = strconv.Atoi(field("took", i))
		if ms, err := strconv.ParseInt(field("at", i), 10, 64); err == nil {
			x.At = time.UnixMilli(ms)
		}
	}
	if _, err := a.s.Answer(r.Context(), viewer(r), answers...); err != nil {
		return err
	}
	if r.Header.Get("X-Part") != "" {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	to := "/review"
	if f.Has("more") {
		to += "?more"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

func (a *Web) undo(w http.ResponseWriter, r *http.Request) error {
	c, err := a.s.Undo(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	http.Redirect(w, r, "/review?card="+c.ID.String(), http.StatusSeeOther)
	return nil
}

type listData struct {
	Cards    []card
	Next     string
	Settings review.Settings
	Reader   string
}

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	var before id.ID
	if s := r.URL.Query().Get("before"); s != "" {
		var err error
		if before, err = id.Parse(s); err != nil {
			return errs.New(errs.NotFound, "this page does not exist")
		}
	}
	list, err := a.s.List(r.Context(), viewer(r), before)
	if err != nil {
		return err
	}
	d := listData{Reader: a.opt.Reader}
	if list.Next != 0 {
		d.Next = "?before=" + list.Next.String()
	}
	if d.Cards, err = a.cards(r, list.Cards); err != nil {
		return err
	}
	if d.Settings, err = a.s.Settings(r.Context(), viewer(r)); err != nil {
		return err
	}
	return a.web.Show(w, r, "cards", d)
}

func (a *Web) add(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	sources := make([]ref.Ref, len(f["source"]))
	for i, s := range f["source"] {
		if sources[i], err = ref.Parse(s); err != nil {
			return errs.New(errs.NotFound, "there is nothing here to make a card from")
		}
	}
	if _, err := a.s.Add(r.Context(), viewer(r), sources...); err != nil {
		return err
	}
	back(w, r, f)
	return nil
}

// back returns to the page of the book where the person was.
func back(w http.ResponseWriter, r *http.Request, f url.Values) {
	http.Redirect(w, r, ui.Local(f.Get("back"), "/review/cards")+"#cards", http.StatusSeeOther)
}

func (a *Web) remove(w http.ResponseWriter, r *http.Request) error {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return errs.New(errs.NotFound, "this page does not exist")
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.Remove(r.Context(), viewer(r), x); err != nil {
		return err
	}
	back(w, r, f)
	return nil
}

func (a *Web) settings(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	var c review.Change
	if f.Has("minutes") {
		n, err := strconv.Atoi(f.Get("minutes"))
		if err != nil {
			n = 0
		}
		c.Minutes = &n
	}
	if f.Has("zone") {
		c.Zone = new(f.Get("zone"))
	}
	if _, err := a.s.Set(r.Context(), viewer(r), c); err != nil {
		return err
	}
	if r.Header.Get("X-Part") != "" {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	back(w, r, f)
	return nil
}

// Today returns how many cards wait for the viewer, and whether they have any card. The HTML is empty when no card waits.
func (a *Web) Today(r *http.Request) (template.HTML, bool, error) {
	p, err := a.s.Plan(r.Context(), viewer(r), false)
	if err != nil {
		return "", false, err
	}
	if len(p.Cards) == 0 {
		all, err := a.s.List(r.Context(), viewer(r), 0)
		return "", len(all.Cards) > 0, err
	}
	h, err := a.web.Part(r, "today", p)
	return h, true, err
}

type button struct {
	Source ref.Ref
	Card   id.ID // zero when there is no card
	Back   string
}

// Button returns the place on the page of a concept, a theorem or a check where the viewer makes a card or removes it. It is empty for a visitor, and for a thing that cannot be a card.
func (a *Web) Button(r *http.Request, source ref.Ref) (template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", nil
	}
	has, err := a.s.Has(r.Context(), v, source)
	if err != nil {
		return "", err
	}
	d := button{source, has[source], r.URL.Path}
	if d.Card == 0 {
		can, err := a.s.Can(r.Context(), v, source)
		if err != nil || len(can) == 0 {
			return "", err
		}
	}
	return a.web.Part(r, "button", d)
}

type offer struct {
	Cards []card
	Has   int // the cards that the viewer has from this section
	Back  string
}

// Offer returns the end of a section with the cards that the viewer can make from it. Nothing makes a card without the person. When they have a card from the section already, it does not ask again.
func (a *Web) Offer(r *http.Request, section ref.Ref) (template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() || a.opt.Questions == nil {
		return "", nil
	}
	list, err := a.opt.Questions(r, section)
	if err != nil {
		return "", err
	}
	has, err := a.s.Has(r.Context(), v, list...)
	if err != nil {
		return "", err
	}
	d := offer{Has: len(has), Back: r.URL.Path}
	if d.Has == 0 {
		can, err := a.s.Can(r.Context(), v, list[:min(len(list), mostOffer)]...)
		if err != nil {
			return "", err
		}
		for _, f := range can {
			d.Cards = append(d.Cards, show(review.Card{Source: f.Source}, f))
		}
	}
	if d.Has+len(d.Cards) == 0 {
		return "", nil
	}
	return a.web.Part(r, "offer", d)
}

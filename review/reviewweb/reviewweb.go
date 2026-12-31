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

	// Home is the page where a session begins and ends, as "/today". The default is the page with all cards.
	Home string

	// End says what the person got from the cards of the day, and what comes next. Both can be empty.
	End func(r *http.Request) (got, next template.HTML, err error)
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
	if opt.Home == "" {
		opt.Home = "/review/cards"
	}
	web, err := u.Web("review", files, ui.Link{URL: "/review/cards", Also: []string{"/review"}, Word: "cards", Icon: "cards", Order: 13, Member: true, Group: "learn"})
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
	Title  string
	Place  string
	URL    string
	Lang   string
	Front  template.HTML
	Back   template.HTML
	Grades []grade
}

// grade is a button of a card, with the time until the card comes back.
type grade struct {
	Name string
	N    int
	Unit string // minutes, hours, days, months or years
}

func show(c review.Card, f review.Face) card {
	return card{Card: c, Title: f.Title, Place: f.Place, URL: f.URL, Lang: f.Lang, Front: template.HTML(f.Front), Back: template.HTML(f.Back)} //nolint:gosec // the library and doc make this HTML
}

func (a *Web) cards(r *http.Request, list []review.Card) ([]card, error) {
	faces, err := a.s.Faces(r.Context(), viewer(r), doc.View{Word: a.ui.Word(r)}, list...)
	out := make([]card, 0, len(list))
	for _, c := range list {
		if f, ok := faces[c.ID]; ok {
			c.Due = c.Due.In(viewer(r).Location())
			out = append(out, show(c, f))
		}
	}
	return out, err
}

// grades gives the four buttons of a card.
func (a *Web) grades(c review.Card) ([]grade, error) {
	ahead, err := a.s.Ahead(c)
	out := make([]grade, len(ahead))
	for i, d := range ahead {
		out[i].Name = review.Grade(i + 1).String()
		out[i].N, out[i].Unit = short(d)
	}
	return out, err
}

// short says a time with one number.
func short(d time.Duration) (n int, unit string) {
	const day = 24 * time.Hour
	of := func(unit time.Duration) int { return int((d + unit/2) / unit) }
	switch {
	case d < time.Hour-time.Minute/2:
		return max(1, of(time.Minute)), "minutes"
	case d < day-time.Hour/2:
		return of(time.Hour), "hours"
	case of(day) < 45:
		return of(day), "days"
	case of(day) < 700:
		return of(day * 365 / 12), "months"
	}
	return of(365 * day), "years"
}

type sessionData struct {
	review.Plan
	Cards   []card
	At      int   // the place of the first card in the session, from 1
	All     int   // the cards of the session, with the ones that are done
	More    int64 // when the person asked for more, in milliseconds, or 0
	None    bool  // the person has no cards at all
	Minutes int   // that the person gave for one day
	Back    grade // the time until the next card, when it comes today
	Got     template.HTML
	Next    template.HTML
	Home    string
	Person  id.ID
	Reader  string
}

// plan returns the plan with its time on the clock of the viewer.
func (a *Web) plan(r *http.Request, more time.Time) (review.Plan, error) {
	v := viewer(r)
	p, err := a.s.Plan(r.Context(), v, more)
	p.Next = p.Next.In(v.Location())
	return p, err
}

func (a *Web) session(w http.ResponseWriter, r *http.Request) error {
	ctx, v, q := r.Context(), viewer(r), r.URL.Query()
	d := sessionData{Person: v.User, Reader: a.opt.Reader, Home: a.opt.Home}
	var more time.Time
	if q.Has("more") {
		ms, _ := strconv.ParseInt(q.Get("more"), 10, 64)
		if ms <= 0 {
			// The address keeps the time of the first page, so that the session has an end.
			http.Redirect(w, r, "/review?more="+strconv.FormatInt(time.Now().UnixMilli(), 10), http.StatusSeeOther)
			return nil
		}
		d.More, more = ms, time.UnixMilli(ms)
	}
	var err error
	if d.Plan, err = a.plan(r, more); err != nil {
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
	d.At, d.All = d.Done+1, d.Done+len(list)
	if d.Cards, err = a.cards(r, list[:min(len(list), atOnce)]); err != nil {
		return err
	}
	for i := range d.Cards {
		if d.Cards[i].Grades, err = a.grades(d.Cards[i].Card); err != nil {
			return err
		}
	}
	set, err := a.s.Settings(ctx, v)
	if err != nil {
		return err
	}
	d.Minutes = set.Minutes
	if wait := time.Until(d.Plan.Next); wait > 0 && wait < 12*time.Hour {
		d.Back.N, d.Back.Unit = short(wait)
	}
	if len(list) == 0 && a.opt.End != nil {
		if d.Got, d.Next, err = a.opt.End(r); err != nil {
			return err
		}
	}
	if d.All == 0 && d.Rest == 0 && d.Plan.Next.IsZero() {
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
	if more := f.Get("more"); more != "" {
		to += "?" + url.Values{"more": {more}}.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return nil
}

func (a *Web) undo(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	c, err := a.s.Undo(r.Context(), viewer(r))
	if err != nil {
		return err
	}
	q := url.Values{"card": {c.ID.String()}}
	if more := f.Get("more"); more != "" {
		q.Set("more", more)
	}
	http.Redirect(w, r, "/review?"+q.Encode(), http.StatusSeeOther)
	return nil
}

type listData struct {
	Plan     review.Plan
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
	if d.Plan, err = a.plan(r, time.Time{}); err != nil {
		return err
	}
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
	if _, err := a.s.Set(r.Context(), viewer(r), c); err != nil {
		return err
	}
	back(w, r, f)
	return nil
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

// Package progressweb has the page with what a person read and knows, and the parts of it that the pages of the books show.
package progressweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words
var files embed.FS

// Volume says how far a person is in a book.
type Volume struct {
	Ref  ref.Ref
	Read int     // the sections that they read
	All  int     // the sections of the book
	Next ref.Ref // the section to go on with, or zero
}

// Options connects the pages with other features.
type Options struct {
	// Cards gives the titles of sections, exercises and concepts. It is necessary.
	Cards ref.Lookup

	// Volumes returns the books of the sections that a person read. The sections have the last one first. It is necessary.
	Volumes func(ctx context.Context, sections []ref.Ref) ([]Volume, error)
}

// Web is the feature with the pages.
type Web struct {
	s   *progress.Service
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *progress.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Cards == nil || opt.Volumes == nil {
		return nil, errs.New(errs.Internal, "progressweb: the options need Cards and Volumes")
	}
	web, err := u.Web("progress", files, ui.Link{URL: "/progress", Word: "progress", Icon: "progress", Order: 18, Member: true, Group: "study"})
	if err != nil {
		return nil, err
	}
	return &Web{s, web, opt}, nil
}

// Name returns "progress.web".
func (a *Web) Name() string { return "progress.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	m.Page("GET /progress", a.page, httpx.Member())
	m.Page("POST /progress/read", a.read, httpx.Member())
	m.Page("POST /progress/said", a.said, httpx.Member())
	m.Page("POST /progress/evidence/{id}/delete", a.remove, httpx.Member())
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

type pageData struct {
	Books  []book
	States []group
}

type book struct {
	Volume
	Card ref.Card
	Go   ref.Card // the next section
}

// group has the concepts with one state, the ones that changed last first.
type group struct {
	State progress.State
	Count int
	First []ref.Card
	Rest  []ref.Card
}

// few is how many concepts of a state the page shows before a person opens the rest.
const few = 12

func (a *Web) page(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), viewer(r)
	done, err := a.s.Sections(ctx, v)
	if err != nil {
		return err
	}
	sections := make([]ref.Ref, len(done))
	for i, d := range done {
		sections[i] = d.Section
	}
	volumes, err := a.opt.Volumes(ctx, sections)
	if err != nil {
		return err
	}
	concepts, err := a.s.All(ctx, v)
	if err != nil {
		return err
	}
	var refs []ref.Ref
	for _, x := range volumes {
		refs = append(refs, x.Ref)
		if !x.Next.IsZero() {
			refs = append(refs, x.Next)
		}
	}
	for _, c := range concepts {
		refs = append(refs, c.Ref)
	}
	cards, err := a.opt.Cards(ctx, refs)
	if err != nil {
		return err
	}
	var d pageData
	for _, x := range volumes {
		d.Books = append(d.Books, book{x, cards[x.Ref], cards[x.Next]})
	}
	for state := progress.Solid; state > progress.Fresh; state-- {
		g := group{State: state}
		for _, c := range concepts {
			if c.State != state {
				continue
			}
			if g.Count++; g.Count <= few {
				g.First = append(g.First, cards[c.Ref])
			} else {
				g.Rest = append(g.Rest, cards[c.Ref])
			}
		}
		if g.Count > 0 {
			d.States = append(d.States, g)
		}
	}
	return a.web.Show(w, r, "progress", d)
}

// Today returns the section to go on with in the book that the viewer read last, and whether they read any section or know any concept. The HTML is empty when there is no such section.
func (a *Web) Today(r *http.Request) (template.HTML, bool, error) {
	ctx, v := r.Context(), viewer(r)
	done, err := a.s.Sections(ctx, v)
	if err != nil {
		return "", false, err
	}
	if len(done) == 0 {
		all, err := a.s.All(ctx, v)
		return "", len(all) > 0, err
	}
	sections := make([]ref.Ref, len(done))
	for i, d := range done {
		sections[i] = d.Section
	}
	volumes, err := a.opt.Volumes(ctx, sections)
	if err != nil {
		return "", false, err
	}
	i := slices.IndexFunc(volumes, func(x Volume) bool { return !x.Next.IsZero() })
	if i < 0 {
		return "", true, nil
	}
	x := volumes[i]
	cards, err := a.opt.Cards(ctx, []ref.Ref{x.Ref, x.Next})
	if err != nil {
		return "", false, err
	}
	h, err := a.web.Part(r, "today", book{x, cards[x.Ref], cards[x.Next]})
	return h, true, err
}

// back returns to the page of the book where the person was.
func back(w http.ResponseWriter, r *http.Request, to, place string) {
	http.Redirect(w, r, ui.Local(to, "/progress")+place, http.StatusSeeOther)
}

func (a *Web) read(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	section, err := ref.Parse(f.Get("section"))
	if err != nil {
		return errs.New(errs.NotFound, "there is no such section")
	}
	act := a.s.Finish
	if f.Has("undo") {
		act = a.s.Undo
	}
	if err := act(r.Context(), viewer(r), section); err != nil {
		return err
	}
	back(w, r, f.Get("back"), "#read")
	return nil
}

func (a *Web) said(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	concept, err := ref.Parse(f.Get("concept"))
	if err != nil {
		return errs.New(errs.NotFound, "there is no such concept")
	}
	if err := a.s.Say(r.Context(), viewer(r), concept, progress.Answer(f.Get("answer"))); err != nil {
		return err
	}
	back(w, r, f.Get("back"), "#state")
	return nil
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
	back(w, r, f.Get("back"), "#state")
	return nil
}

type finish struct {
	Section ref.Ref
	Back    string
	At      time.Time // zero when the person did not read it
}

// Finish returns the end of a section, where the viewer says that they read it. For a visitor the result is empty.
func (a *Web) Finish(r *http.Request, section ref.Ref) (template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", nil
	}
	read, err := a.s.WhenRead(r.Context(), v, section)
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "finish", finish{section, r.URL.Path, read[section]})
}

// Finished says which sections the viewer read.
func (a *Web) Finished(r *http.Request, sections ...ref.Ref) (map[ref.Ref]bool, error) {
	read, err := a.s.WhenRead(r.Context(), viewer(r), sections...)
	out := make(map[ref.Ref]bool, len(read))
	for x := range read {
		out[x] = true
	}
	return out, err
}

type state struct {
	progress.Concept
	Back    string
	Reasons []reason
}

type reason struct {
	progress.Evidence
	Back string
	Card ref.Card // the section or the exercise
}

// State returns what the viewer knows of a concept, with the reasons. For a visitor the result is empty.
func (a *Web) State(r *http.Request, concept ref.Ref) (template.HTML, error) {
	v := viewer(r)
	if !v.SignedIn() {
		return "", nil
	}
	c, err := a.s.Get(r.Context(), v, concept)
	if err != nil {
		return "", err
	}
	var about []ref.Ref
	for _, e := range c.Evidence {
		if !e.About.IsZero() && !slices.Contains(about, e.About) {
			about = append(about, e.About)
		}
	}
	cards, err := a.opt.Cards(r.Context(), about)
	if err != nil {
		return "", err
	}
	d := state{Concept: c, Back: r.URL.Path}
	for _, e := range c.Evidence {
		d.Reasons = append(d.Reasons, reason{e, d.Back, cards[e.About]})
	}
	return a.web.Part(r, "state", d)
}

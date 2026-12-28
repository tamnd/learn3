// Package pathweb has the pages of the paths to a goal: the list, one path with its steps, the form for a new path, the short check of what a person knows, and the editor.
package pathweb

import (
	"context"
	"embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed pages words assets
var files embed.FS

// Place says where a section stands.
type Place struct {
	Book   ref.Card
	Number string // of the section, as "2.3"
}

// Question asks whether a person knows a concept.
type Question struct {
	Concept  ref.Ref // zero when there is nothing more to ask
	Exercise ref.Ref // an example, or zero
	Open     int     // how many concepts the check does not know about
}

// Options connects the pages with other features.
type Options struct {
	// Cards gives the titles of the things in a path. It is necessary.
	Cards ref.Lookup

	// Search finds things to learn by a part of their names, the best ones first. Without it, there is no form that finds a goal or a step.
	Search func(ctx context.Context, words string, most int) ([]ref.Card, error)

	// Places says where sections stand, so that a long path has a heading for each book.
	Places func(ctx context.Context, things []ref.Ref) (map[ref.Ref]Place, error)

	// Page returns the address of the page where a person works on an exercise. Without it, a step has the address of its card.
	Page func(exercise ref.Ref) string

	// Ask finds the next question of the check. No has the concepts that the person does not know. Without it, there is no check.
	Ask func(ctx context.Context, v access.Viewer, goals, no []ref.Ref) (Question, error)

	// Say stores an answer of the check: whether the person can work with a concept, or only saw it. It is necessary with Ask.
	Say func(ctx context.Context, v access.Viewer, concept ref.Ref, can bool) error

	// Starts returns the first words of an exercise as HTML.
	Starts func(ctx context.Context, things []ref.Ref, lang string) (map[ref.Ref]string, error)

	// Report shows the link to the form that tells the moderators about a path.
	Report bool
}

// Web is the feature with the pages.
type Web struct {
	s   *path.Service
	u   *ui.UI
	web *ui.Web
	opt Options
}

// New reads the files of the pages.
func New(s *path.Service, u *ui.UI, opt Options) (*Web, error) {
	if opt.Cards == nil || opt.Ask != nil && opt.Say == nil {
		return nil, errs.New(errs.Internal, "pathweb: the options need Cards, and Say with Ask")
	}
	web, err := u.Web("path", files, ui.Link{URL: "/paths", Word: "paths", Icon: "path", Order: 13, Member: true, Group: "study"})
	if err != nil {
		return nil, err
	}
	return &Web{s, u, web, opt}, nil
}

// Name returns "path.web".
func (a *Web) Name() string { return "path.web" }

// Routes adds the pages.
func (a *Web) Routes(m *httpx.Mux) {
	member := httpx.Member()
	m.Page("GET /paths", a.list)
	m.Page("POST /paths", a.make, member)
	m.Page("GET /paths/new", a.new, member)
	m.Page("GET /paths/check", a.check, member)
	m.Page("POST /paths/check", a.answer, member)
	m.Page("GET /paths/{id}", a.show)
	m.Page("POST /paths/{id}/tick", a.tick, member)
	m.Page("POST /paths/{id}/away", a.away, member)
	m.Page("POST /paths/{id}/copy", a.take, member)
	m.Page("GET /paths/{id}/delete", a.sure, member)
	m.Page("POST /paths/{id}/delete", a.delete, member)
	m.Page("GET /paths/{id}/edit", a.editor, member)
	m.Page("POST /paths/{id}/edit", a.edit, member)
	m.Page("GET /paths/{id}/add", a.adder, member)
	m.Page("POST /paths/{id}/add", a.add, member)
	m.Page("GET /paths/{id}/steps/{step}", a.stepPage, member)
	m.Page("POST /paths/{id}/steps/{step}", a.step, member)
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

var errPage = errs.New(errs.NotFound, "this page does not exist")

// open reads the path in the address.
func (a *Web) open(r *http.Request) (path.Path, error) {
	x, err := id.Parse(r.PathValue("id"))
	if err != nil {
		return path.Path{}, errPage
	}
	return a.s.Get(r.Context(), viewer(r), x)
}

// mine reads a path of the viewer.
func (a *Web) mine(r *http.Request) (path.Path, error) {
	p, err := a.open(r)
	if err == nil && !p.Mine(viewer(r)) {
		err = errPage
	}
	return p, err
}

func to(w http.ResponseWriter, r *http.Request, address string) error {
	http.Redirect(w, r, address, http.StatusSeeOther)
	return nil
}

// line is a step on a page.
type line struct {
	path.Step
	Card   ref.Card
	Number string
	URL    string
}

// Named says that the step is about a thing that is still there.
func (l line) Named() bool { return l.URL != "" }

// lines finds the titles of steps, and the books that they are from.
func (a *Web) lines(ctx context.Context, steps []path.Step) ([]line, map[ref.Ref]Place, error) {
	var refs []ref.Ref
	for _, k := range steps {
		if !k.Ref.IsZero() {
			refs = append(refs, k.Ref)
		}
	}
	cards, err := a.opt.Cards(ctx, refs)
	if err != nil {
		return nil, nil, err
	}
	var places map[ref.Ref]Place
	if a.opt.Places != nil {
		if places, err = a.opt.Places(ctx, refs); err != nil {
			return nil, nil, err
		}
	}
	out := make([]line, len(steps))
	for i, k := range steps {
		c := cards[k.Ref]
		out[i] = line{Step: k, Card: c, Number: places[k.Ref].Number, URL: c.URL}
		if k.Ref.Kind == ref.Exercise && c.URL != "" && a.opt.Page != nil {
			out[i].URL = a.opt.Page(k.Ref)
		}
	}
	return out, places, nil
}

// group has steps from one book that follow each other.
type group struct {
	Book  ref.Card // empty for steps that are not in a book
	Lines []line
	Done  int
	Open  bool // the page shows the steps at once
}

// few is how many steps a path can have for the page to show all of them at once.
const few = 40

func groups(lines []line, places map[ref.Ref]Place, next int) (out []group) {
	for _, l := range lines {
		book := places[l.Ref].Book
		if n := len(out); n == 0 || out[n-1].Book.Ref != book.Ref {
			out = append(out, group{Book: book, Open: len(lines) <= few})
		}
		g := &out[len(out)-1]
		g.Lines = append(g.Lines, l)
		if l.Done {
			g.Done++
		}
		if l.ID != 0 && l.ID == next {
			g.Open = true
		}
	}
	return out
}

// row is a path in a list.
type row struct {
	path.Path
	URL string
	Go  *line // the next step
}

type listData struct {
	Mine, Away []row
	Others     []row
	Next       string
	Search     bool
	First      bool // it is the first part of the public paths, so the page also has the own ones
}

func (a *Web) rows(ctx context.Context, list []path.Path) ([]row, error) {
	var steps []path.Step
	for _, p := range list {
		if p.Next != nil {
			steps = append(steps, *p.Next)
		}
	}
	lines, _, err := a.lines(ctx, steps)
	out := make([]row, len(list))
	for i, p := range list {
		out[i] = row{Path: p, URL: path.URL(p.ID)}
		if p.Next != nil && err == nil {
			out[i].Go, lines = &lines[0], lines[1:]
		}
	}
	return out, err
}

func (a *Web) list(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), viewer(r)
	before, _ := id.Parse(r.URL.Query().Get("before")) // a wrong number shows the first part
	d := listData{First: before == 0, Search: a.opt.Search != nil}
	if v.SignedIn() && d.First {
		list, err := a.s.Mine(ctx, v)
		if err != nil {
			return err
		}
		rows, err := a.rows(ctx, list)
		if err != nil {
			return err
		}
		for _, p := range rows {
			if p.Away.IsZero() {
				d.Mine = append(d.Mine, p)
			} else {
				d.Away = append(d.Away, p)
			}
		}
	}
	list, err := a.s.Public(ctx, v, 0, before)
	if err != nil {
		return err
	}
	for _, p := range list.Paths {
		if !p.Mine(v) {
			d.Others = append(d.Others, row{Path: p, URL: path.URL(p.ID)})
		}
	}
	if list.Next != 0 {
		d.Next = list.Next.String()
	}
	return a.web.Show(w, r, "paths", d)
}

// Today returns the next step of each path of the viewer, and whether they have any path. The HTML is empty when no step waits.
func (a *Web) Today(r *http.Request) (template.HTML, bool, error) {
	ctx, v := r.Context(), viewer(r)
	list, err := a.s.Active(ctx, v)
	if err != nil {
		return "", false, err
	}
	if len(list) == 0 {
		all, err := a.s.Mine(ctx, v)
		return "", len(all) > 0, err
	}
	rows, err := a.rows(ctx, list)
	if err != nil {
		return "", false, err
	}
	h, err := a.web.Part(r, "today", struct {
		Rows []row
		Back string
	}{rows, r.URL.Path})
	return h, true, err
}

type shown struct {
	path.Path
	Mine   bool
	URL    string
	Go     *line
	Groups []group
	Source ref.Card // the path that this one is a copy of, when the viewer can read it
	Report bool
}

func (a *Web) show(w http.ResponseWriter, r *http.Request) error {
	p, err := a.open(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	lines, places, err := a.lines(ctx, p.Steps)
	if err != nil {
		return err
	}
	d := shown{Path: p, Mine: p.Mine(v), URL: path.URL(p.ID), Report: a.opt.Report && v.SignedIn() && !p.Mine(v)}
	next := 0
	if d.Mine && p.Next != nil {
		next = p.Next.ID
		for i := range lines {
			if lines[i].ID == next {
				d.Go = &lines[i]
			}
		}
	}
	d.Groups = groups(lines, places, next)
	if p.Source != 0 {
		x := ref.Of(ref.Path, p.Source)
		cards, err := a.opt.Cards(ctx, []ref.Ref{x})
		if err != nil {
			return err
		}
		d.Source = cards[x]
	}
	return a.web.Show(w, r, "path", d)
}

// step number of an address or a button. A wrong one is 0, and no step has it.
func number(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return n
}

func place(step int) string { return "#step-" + strconv.Itoa(step) }

func (a *Web) tick(w http.ResponseWriter, r *http.Request) error {
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	do, which, _ := strings.Cut(f.Get("do"), ":")
	step := number(which)
	if err := a.s.Tick(r.Context(), viewer(r), p.ID, step, do == "tick"); err != nil {
		return err
	}
	if back := f.Get("back"); back != "" {
		return to(w, r, ui.Local(back, "/paths"))
	}
	return to(w, r, path.URL(p.ID)+place(step))
}

func (a *Web) away(w http.ResponseWriter, r *http.Request) error {
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	if _, err := a.s.Change(r.Context(), viewer(r), p.ID, path.Change{Away: new(p.Away.IsZero())}); err != nil {
		return err
	}
	if p.Away.IsZero() {
		return to(w, r, "/paths")
	}
	return to(w, r, path.URL(p.ID))
}

func (a *Web) take(w http.ResponseWriter, r *http.Request) error {
	p, err := a.open(r)
	if err != nil {
		return err
	}
	if p, err = a.s.Take(r.Context(), viewer(r), p.ID); err != nil {
		return err
	}
	return to(w, r, path.URL(p.ID))
}

func (a *Web) sure(w http.ResponseWriter, r *http.Request) error {
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	return a.web.Show(w, r, "delete", p)
}

func (a *Web) delete(w http.ResponseWriter, r *http.Request) error {
	p, err := a.mine(r)
	if err != nil {
		return err
	}
	if err := a.s.Delete(r.Context(), viewer(r), p.ID); err != nil {
		return err
	}
	return to(w, r, "/paths")
}

// Inspect shows a path to a moderator.
func (a *Web) Inspect(r *http.Request, object ref.Ref) (template.HTML, error) {
	x, ok := object.ID()
	if !ok {
		return "", nil
	}
	p, err := a.s.Get(r.Context(), viewer(r), x)
	if errs.KindOf(err) == errs.NotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return a.web.Part(r, "words", p)
}

// refs reads the parameters with one name.
func refs(q url.Values, name string) (out []ref.Ref, err error) {
	for _, text := range q[name] {
		x, err := ref.Parse(text)
		if err != nil {
			return nil, errPage
		}
		out = append(out, x)
	}
	return out, nil
}

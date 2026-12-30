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
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

//go:embed assets pages words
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

	// Books returns the HTML of the book that the viewer reads now, and of the other ones that they began.
	Books func(r *http.Request) (template.HTML, error)

	// Days returns the HTML of the days on which the viewer worked.
	Days func(r *http.Request) (template.HTML, error)

	// Work returns what the viewer did in a time besides the reading. The end of the time is not in it, and the order is not important.
	Work func(ctx context.Context, v access.Viewer, from, to time.Time) ([]Work, error)

	// Tried says how many exercises the viewer tried, and how many of them for the first time since a time.
	Tried func(ctx context.Context, v access.Viewer, since time.Time) (all, fresh int, err error)
}

// Kind is a kind of work.
type Kind int

// The kinds of work for the diary.
const (
	Exercise Kind = iota // a try at an exercise
	Card                 // an answer to a card
	Note                 // a note that the person wrote or changed
)

// Work is something that a person did besides the reading.
type Work struct {
	Kind  Kind
	At    time.Time
	Right bool   // for an exercise and for a card
	URL   string // of a note
	Title string // of a note. It can be empty
	Start string // the first words of a note, as HTML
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
	web, err := u.Web("progress", files, ui.Link{URL: "/progress", Word: "progress", Icon: "progress", Order: 40, Member: true})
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
	m.Page("GET /progress/concepts", a.concepts, httpx.Member())
	m.Page("POST /progress/read", a.read, httpx.Member())
	m.Page("POST /progress/said", a.said, httpx.Member())
	m.Page("POST /progress/evidence/{id}/delete", a.remove, httpx.Member())
}

func viewer(r *http.Request) access.Viewer { return access.From(r.Context()) }

type book struct {
	Volume
	Card ref.Card
	Go   ref.Card // the next section
}

type pageData struct {
	Concepts, Sections, Exercises number
	Practice                      bool // the site has exercises
	Books, Days                   template.HTML
	Diary                         diary
	None                          bool // the person did nothing yet
}

// number is one of the large numbers at the top.
type number struct{ All, New int }

func (a *Web) page(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), viewer(r)
	where := v.Location()
	today := day.Of(a.s.Now().In(where))
	week := today.Monday()
	since := week.Start(where)
	read, err := a.s.Sections(ctx, v)
	if err != nil {
		return err
	}
	known, err := a.s.All(ctx, v)
	if err != nil {
		return err
	}
	d := pageData{Practice: a.opt.Tried != nil}
	if d.Sections, err = a.sections(ctx, read, since); err != nil {
		return err
	}
	for _, c := range known {
		if c.State == progress.Fresh {
			continue
		}
		d.Concepts.All++
		if !c.First.Before(since) {
			d.Concepts.New++
		}
	}
	if a.opt.Tried != nil {
		if d.Exercises.All, d.Exercises.New, err = a.opt.Tried(ctx, v, since); err != nil {
			return err
		}
	}
	for _, x := range []struct {
		to   *template.HTML
		from func(r *http.Request) (template.HTML, error)
	}{{&d.Books, a.opt.Books}, {&d.Days, a.opt.Days}} {
		if x.from == nil {
			continue
		}
		if *x.to, err = x.from(r); err != nil {
			return err
		}
	}
	// A wrong address of a week is this week.
	if x, err := day.Parse(r.URL.Query().Get("week")); err == nil && x <= today {
		week = x.Monday()
	}
	if d.Diary, err = a.diary(r, week, read, known); err != nil {
		return err
	}
	d.Diary.Now = week == today.Monday()
	d.None = d.Concepts.All+len(read)+d.Exercises.All == 0 && len(d.Diary.Days) == 0 && d.Diary.Older == ""
	return a.web.Show(w, r, "progress", d)
}

// sections counts as the page of a book does: only the sections with a number.
func (a *Web) sections(ctx context.Context, read []progress.Done, since time.Time) (n number, err error) {
	var all, fresh []ref.Ref
	for _, x := range read {
		all = append(all, x.Section)
		if !x.At.Before(since) {
			fresh = append(fresh, x.Section)
		}
	}
	for _, x := range []struct {
		to   *int
		list []ref.Ref
	}{{&n.All, all}, {&n.New, fresh}} {
		volumes, err := a.opt.Volumes(ctx, x.list)
		if err != nil {
			return n, err
		}
		for _, v := range volumes {
			*x.to += v.Read
		}
	}
	return n, nil
}

// diary has what a person did in a week. It needs no work of the person.
type diary struct {
	Now          bool // it is this week
	First, Last  time.Time
	Older, Newer string // the weeks for the links, or empty
	Days         []entry
}

// entry is a day with work.
type entry struct {
	Weekday       int // 1 is Monday
	Day           time.Time
	Read, More    []ref.Card // the sections, and the rest of them after a day with many
	New           []ref.Card // the concepts that the person met on this day
	Others        int        // how many concepts of the day are not in New
	Tries, Solved int
	Cards, Kept   int // the answers to cards, and how many of them were right
	Notes         []Work
}

// lookBack is how many weeks before a week the page looks for older work. The sections and the concepts are found at any time.
const lookBack = 8

// most is how many sections and concepts of one day the diary shows.
const most = 6

func (a *Web) diary(r *http.Request, week day.Day, read []progress.Done, known []progress.Concept) (d diary, err error) {
	ctx, v := r.Context(), viewer(r)
	where := v.Location()
	d.First, d.Last = week.Time(), (week + 6).Time()
	start, end := week.Start(where), (week + 7).Start(where)
	var days [7]entry
	var last time.Time // of the older work
	at := func(t time.Time) *entry {
		if t.Before(start) && t.After(last) {
			last = t
		}
		if t.Before(start) || !t.Before(end) {
			return nil
		}
		return &days[day.Of(t.In(where))-week]
	}
	var work []Work
	if a.opt.Work != nil {
		if work, err = a.opt.Work(ctx, v, (week - 7*lookBack).Start(where), end); err != nil {
			return d, err
		}
	}
	var refs []ref.Ref
	for _, x := range read {
		if at(x.At) != nil {
			refs = append(refs, x.Section)
		}
	}
	for _, c := range known {
		if c.State > progress.Fresh && at(c.First) != nil {
			refs = append(refs, c.Ref)
		}
	}
	cards, err := a.opt.Cards(ctx, refs)
	if err != nil {
		return d, err
	}
	for _, x := range slices.Backward(read) {
		if e, c := at(x.At), cards[x.Section]; e != nil && c.URL != "" {
			e.Read = append(e.Read, c)
		}
	}
	for _, x := range slices.Backward(known) {
		if e, c := at(x.First), cards[x.Ref]; e != nil && c.URL != "" {
			e.New = append(e.New, c)
		}
	}
	for _, x := range work {
		e := at(x.At)
		if e == nil {
			continue
		}
		switch x.Kind {
		case Exercise:
			e.Tries++
			if x.Right {
				e.Solved++
			}
		case Card:
			e.Cards++
			if x.Right {
				e.Kept++
			}
		case Note:
			e.Notes = append(e.Notes, x)
		}
	}
	for i := range slices.Backward(days[:]) {
		e := &days[i]
		if len(e.Read)+len(e.New)+e.Tries+e.Cards+len(e.Notes) > 0 {
			if len(e.Read) > most+1 { // one line for one more section helps nobody
				e.Read, e.More = e.Read[:most], e.Read[most:]
			}
			if len(e.New) > most+1 {
				e.New, e.Others = e.New[:most], len(e.New)-most
			}
			e.Weekday, e.Day = i+1, (week + day.Day(i)).Time()
			d.Days = append(d.Days, *e)
		}
	}
	if !last.IsZero() {
		d.Older = day.Of(last.In(where)).Monday().String()
	}
	if now := a.s.Now().In(where); !end.After(now) {
		d.Newer = (week + 7).String()
	}
	return d, nil
}

// group has the concepts with one state, the ones that changed last first.
type group struct {
	State progress.State
	Tile  int // the color, from 1 to 3
	Count int
	First []ref.Card
	Rest  []ref.Card
}

// few is how many concepts of a state the page shows before a person opens the rest.
const few = 24

func (a *Web) concepts(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), viewer(r)
	concepts, err := a.s.All(ctx, v)
	if err != nil {
		return err
	}
	refs := make([]ref.Ref, len(concepts))
	for i, c := range concepts {
		refs[i] = c.Ref
	}
	cards, err := a.opt.Cards(ctx, refs)
	if err != nil {
		return err
	}
	var groups []group
	for state := progress.Solid; state > progress.Fresh; state-- {
		g := group{State: state, Tile: min(int(state), 3)}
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
			groups = append(groups, g)
		}
	}
	return a.web.Show(w, r, "concepts", groups)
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

package groupweb

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// Reading is what the goal of a group needs from the books and from the learning of its people.
type Reading interface {
	// Shelves returns the books that the viewer reads now, and all books by shelf.
	Shelves(r *http.Request) (now []Book, all []Shelf, err error)

	// Chapters returns the chapters of a book.
	Chapters(r *http.Request, book ref.Ref) ([]Chapter, error)

	// Chapter returns the chapter of a section, and false when no book has it now.
	Chapter(r *http.Request, section ref.Ref) (Chapter, bool, error)

	// Read returns which of the sections some people read, the last one first. The people let the viewer see it.
	Read(ctx context.Context, people []id.ID, sections []ref.Ref) ([]Mark, error)

	// Days returns the days on which some people worked, or nil when the site does not count them. The people let the viewer see it.
	Days(ctx context.Context, people []id.ID, first, last day.Day) (map[id.ID][]day.Day, error)
}

// Shelf is the books of one part of a subject.
type Shelf struct {
	Name  template.HTML
	Books []Book
}

// Book is a book that a group can read.
type Book struct {
	Ref   ref.Ref
	URL   string
	Name  template.HTML
	Cover ui.Cover
}

// Chapter is what a group reads together.
type Chapter struct {
	Thing  ref.Ref // its first page
	Number string
	Name   template.HTML
	Plain  string // the name without formulas
	Book   Book
	Steps  []Step // the sections with a number
}

// Step is a section of the chapter.
type Step struct {
	Ref    ref.Ref
	URL    string
	Number string
	Title  string // without formulas
}

// Mark says that a person read a section.
type Mark struct {
	Person  id.ID
	Section ref.Ref
}

// goal is the part of the page of a group with what its people read together.
type goal struct {
	group.Goal
	Group string // the address of the group
	Plans bool   // the viewer can change the goal
	Room  string // the address where the people talk about the chapter, or nothing
	Set   bool   // there is a goal, and a book has it
	Chapter

	when
	Read, All int      // the sections that the people read together, and the ones that they have to read
	Before    ui.Faces // the people who read none of the sections yet
	Fields    []field
	Next      *Step // the first section that the viewer did not read
	Ready     bool  // all who show their place read all sections

	Week []week
}

// when is the last day of a goal.
type when struct {
	Weekday string    // the word of the day, when it is one of the next seven
	Day     time.Time // the day of the goal, or zero
	Over    bool      // the day is in the past
}

func until(last, now day.Day) (w when) {
	if last == 0 {
		return w
	}
	w.Day, w.Over = last.Time(), last < now
	if !w.Over && last < now+7 {
		w.Weekday = "weekday_" + strconv.Itoa(int(last-last.Monday()))
	}
	return w
}

// field is a section with the people who are there now.
type field struct {
	Step
	ui.Faces
}

// week has the days from Monday to Sunday on which a person worked.
type week struct {
	access.Person
	Days [7]bool
	Sum  int
}

func ids(people []access.Person) []id.ID {
	out := make([]id.ID, len(people))
	for i, p := range people {
		out[i] = p.ID
	}
	return out
}

func today(v access.Viewer) day.Day { return day.Of(time.Now().In(v.Location())) }

// goal returns what a member sees of the goal, or nil on a site without books.
func (a *Web) goal(r *http.Request, d groupData, channels []group.Channel) (*goal, error) {
	if a.opt.Reading == nil || !d.Member {
		return nil, nil
	}
	ctx, v := r.Context(), viewer(r)
	found, err := a.s.Goal(ctx, v, d.ID)
	if err != nil {
		return nil, err
	}
	g := &goal{Goal: found, Group: d.URL(), Plans: d.Rights.Has(group.EditPlan)}
	if !g.Aim.Thing.IsZero() {
		if g.Chapter, g.Set, err = a.opt.Reading.Chapter(r, g.Aim.Thing); err != nil {
			return nil, err
		}
	}
	now := today(v)
	if g.Set && a.opt.Room != nil {
		g.Room = a.opt.Room(channels)
	}
	if g.Set {
		if err := a.places(ctx, g); err != nil {
			return nil, err
		}
		g.when = until(g.Until, now)
	}
	if len(g.People) == 0 {
		return g, nil
	}
	monday := now.Monday()
	days, err := a.opt.Reading.Days(ctx, ids(g.People), monday, monday+6)
	if err != nil || days == nil {
		return g, err
	}
	for _, p := range g.People {
		w := week{Person: p}
		for _, x := range days[p.ID] {
			w.Days[x-monday], w.Sum = true, w.Sum+1
		}
		g.Week = append(g.Week, w)
	}
	return g, nil
}

// Next returns the address of the first section of the goal of a group that the viewer did not read, or nothing. The viewer is a member.
func (a *Web) Next(r *http.Request, x id.ID) (string, error) {
	g, err := a.s.Goal(r.Context(), viewer(r), x)
	if err != nil || g.Thing.IsZero() || a.opt.Reading == nil {
		return "", err
	}
	c, ok, err := a.opt.Reading.Chapter(r, g.Thing)
	if err != nil || !ok {
		return "", err
	}
	sections := make([]ref.Ref, len(c.Steps))
	for i, s := range c.Steps {
		sections[i] = s.Ref
	}
	marks, err := a.opt.Reading.Read(r.Context(), []id.ID{viewer(r).User}, sections)
	for _, s := range c.Steps {
		if err == nil && !slices.ContainsFunc(marks, func(m Mark) bool { return m.Section == s.Ref }) {
			return s.URL, nil
		}
	}
	return "", err
}

// places puts each person at the last section that they read. The viewer is always there, but only they see it before they show it.
func (a *Web) places(ctx context.Context, g *goal) error {
	people, sections := g.People, make([]ref.Ref, len(g.Steps))
	if !slices.ContainsFunc(people, func(p access.Person) bool { return p.ID == g.Me.ID }) {
		people = append(slices.Clone(people), g.Me)
	}
	at := map[ref.Ref]int{}
	for i, s := range g.Steps {
		sections[i], at[s.Ref] = s.Ref, i
		g.Fields = append(g.Fields, field{Step: s})
	}
	marks, err := a.opt.Reading.Read(ctx, ids(people), sections)
	if err != nil {
		return err
	}
	place, sum, mine := map[id.ID]int{}, map[id.ID]int{}, make([]bool, len(sections))
	for _, m := range marks {
		if _, ok := place[m.Person]; !ok {
			place[m.Person] = at[m.Section]
		}
		sum[m.Person]++
		if m.Person == g.Me.ID {
			mine[at[m.Section]] = true
		}
	}
	for _, p := range people {
		if i, ok := place[p.ID]; ok {
			g.Fields[i].Add(p)
		} else {
			g.Before.Add(p)
		}
	}
	for _, p := range g.People {
		g.Read, g.All = g.Read+sum[p.ID], g.All+len(sections)
	}
	g.Ready = g.All > 0 && g.Read == g.All
	if i := slices.Index(mine, false); i >= 0 {
		g.Next = &g.Steps[i]
	}
	return nil
}

// aims is the page where a group chooses what it reads.
type aims struct {
	groupData
	Now      []Book  // that the viewer reads
	All      []Shelf // when no book is chosen
	Chosen   *Book
	Chapters []Chapter
	Thing    ref.Ref // the chapter that is chosen
	Until    string
	First    string // the first day that can be chosen
	Last     string
	Show     bool
	Has      bool // the group has a goal now
}

func (a *Web) goalPage(w http.ResponseWriter, r *http.Request) error {
	d, g, err := a.plans(r)
	if err != nil {
		return err
	}
	book, _ := ref.Parse(r.URL.Query().Get("book")) // without a book the page has all of them
	c := aims{groupData: d, Thing: g.Thing, Show: g.Shows, Has: !g.Thing.IsZero()}
	if g.Until >= today(viewer(r)) {
		c.Until = g.Until.String()
	}
	if err := a.offers(r, &c, book); err != nil {
		return err
	}
	return a.web.Show(w, r, "goal", c)
}

// plans returns the group and its goal for a person who can change it.
func (a *Web) plans(r *http.Request) (d groupData, g group.Goal, err error) {
	if a.opt.Reading == nil {
		return d, g, errPage
	}
	if d, err = a.one(r); err != nil {
		return d, g, err
	}
	if !d.Rights.Has(group.EditPlan) {
		return d, g, errs.New(errs.Denied, "you do not have the right to do this in the group")
	}
	g, err = a.s.Goal(r.Context(), viewer(r), d.ID)
	return d, g, err
}

// offers fills the page with the chapters of a book, or with all books.
func (a *Web) offers(r *http.Request, c *aims, book ref.Ref) (err error) {
	first := today(viewer(r))
	c.First, c.Last = first.String(), (first + group.MaxAhead).String()
	if book.IsZero() {
		c.Now, c.All, err = a.opt.Reading.Shelves(r)
		return err
	}
	if c.Chapters, err = a.opt.Reading.Chapters(r, book); err == nil && len(c.Chapters) > 0 {
		c.Chosen = &c.Chapters[0].Book
	}
	return err
}

func (a *Web) setGoal(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	ctx, v := r.Context(), viewer(r)
	if f.Get("do") == "end" {
		if err := a.s.EndGoal(ctx, v, x); err != nil {
			return err
		}
		return to(w, r, group.URL(x))
	}
	aim := group.Aim{}
	aim.Thing, _ = ref.Parse(f.Get("thing")) // the service says that a chapter is missing
	if text := strings.TrimSpace(f.Get("until")); text != "" {
		if aim.Until, err = day.Parse(text); err != nil {
			err = errs.Field("until", "choose a day from today to one year ahead")
		}
	}
	if err == nil {
		err = a.s.SetGoal(ctx, v, x, aim)
	}
	if err == nil {
		if err := a.s.ShowPlace(ctx, v, x, f.Has("show")); err != nil {
			return err
		}
		return to(w, r, group.URL(x))
	}
	d, g, broken := a.plans(r)
	if broken != nil {
		return cmp.Or(err, broken)
	}
	c := aims{groupData: d, Thing: aim.Thing, Until: f.Get("until"), Show: f.Has("show"), Has: !g.Thing.IsZero()}
	book, _ := ref.Parse(f.Get("book"))
	if broken := a.offers(r, &c, book); broken != nil {
		return broken
	}
	return a.web.Fail(w, r, "goal", c, err)
}

func (a *Web) setPlace(w http.ResponseWriter, r *http.Request) error {
	x, err := number(r)
	if err != nil {
		return err
	}
	f, err := httpx.Form(r)
	if err != nil {
		return err
	}
	if err := a.s.ShowPlace(r.Context(), viewer(r), x, f.Get("show") == "yes"); err != nil {
		return err
	}
	return to(w, r, group.URL(x))
}

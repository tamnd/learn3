package full

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/group"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/libraryweb"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/path"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/want"
	"github.com/tamnd/learn3/want/wantweb"
)

// The page for a day stays short, so that a person can come to its end.
const (
	otherSteps  = 5 // behind "Choose another"
	newConcepts = 9
	wrongNames  = 3
	ownToday    = 2 // steps of a path that the person does outside the site
	dayTries    = 2 // the exercises of one day
	mostWanted  = 10
	mostShared  = 5 // the groups whose chapter can be the next step
	recentReads = 8 // the sections of the last days that give the exercises

	lately = 7 * 24 * time.Hour
)

// today is the first page of a person who studies. It says what to do now, how long it takes, and what the person got from the last days. It has an end: when the plan is done, it does not ask for more.
type today struct {
	web   *ui.Web
	books *libraryweb.Web
	cards func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error)
	needs func(ctx context.Context, things []ref.Ref) (map[ref.Ref]wantweb.Ready, error) // nil when nobody knows what a person knows

	// Each of these is nil when the site does not have the feature.
	known     *progress.Service
	exercises *practice.Service
	deck      *review.Service
	paths     *path.Service
	wanted    *want.Service
	days      *rhythm.Service
	notes     *note.Service
	meetings  func(r *http.Request) (template.HTML, bool, error)
	groups    *group.Service                               // only when a group can read a chapter
	circles   func(r *http.Request) (template.HTML, error) // the groups of the person
}

func (today) Name() string { return "today" }

func (t today) Routes(m *httpx.Mux) {
	m.Page("GET /today", t.show, httpx.Member())
	m.Page("GET /start", t.choose, httpx.Member())
	m.Page("GET /start/{subject}/{path}", t.where, httpx.Member())
	m.Page("POST /start/{subject}/{path}", t.start, httpx.Member())
}

// todayData is what the page shows.
type todayData struct {
	Now     time.Time // in the zone of the person
	Weekday int       // from 0 for Monday
	Hello   string    // the part of the day, or empty when nobody knows the zone

	First  *choice
	Others []choice
	Path   bool          // the site has paths
	Next   template.HTML // books to go on with, for a person without a next step
	Start  *firstBooks   // instead of Next, for a person who did nothing yet

	Plan []task
	Did  int // the tasks that are done
	Left int // minutes

	Rhythm *rhythm.State
	Week   []weekday

	Heads []head
	All   int // the concepts that the person knows something of
	Wrong []ref.Card
	Tries bool // the site has exercises

	Groups   template.HTML
	Meetings template.HTML
	Once     *note.Note // what the person wrote some time ago
	About    ref.Card   // the section of it
}

// Practise returns the address of an exercise about the concepts that were wrong. It is empty when the site has no exercises.
func (d todayData) Practise() string {
	if !d.Tries {
		return ""
	}
	q := url.Values{}
	for _, c := range d.Wrong {
		q.Add("about", c.Ref.String())
	}
	return "/practice/next?" + q.Encode()
}

// Done says that the plan is at its end.
func (d todayData) Done() bool { return len(d.Plan) > 0 && d.Did == len(d.Plan) }

// choice is a next step with the reason for it.
type choice struct {
	libraryweb.Step
	Why   string // begun, path, group, book, list or chosen
	Path  *path.Path
	Group string // the name of the group that reads it
}

// task is a line of the plan.
type task struct {
	Kind    string // cards, step, tries or own
	Done    bool
	N       int // how many cards, sections or exercises
	More    bool
	Right   int
	Minutes int
	URL     string
	Name    template.HTML
	Number  string
	Under   template.HTML
	Step    ref.Kind   // of the thing to do, for a step
	Path    *path.Path // for a step of a path that the person ticks
}

type weekday struct {
	Number    int // from 0 for Monday
	On, Today bool
}

type head struct {
	ref.Card
	Tile int
}

// place returns the page that shows a path. For the plan of a group, it is the page of the channel.
func place(p *path.Path) string {
	if p.Channel != 0 {
		return path.PlanURL(p.Channel)
	}
	return path.URL(p.ID)
}

func (c choice) PathURL() string { return place(c.Path) }

// PathURL returns the page of the path of a task.
func (c task) PathURL() string { return place(c.Path) }

// Tick returns the address that ticks the step of a path.
func (c task) Tick() string { return path.URL(c.Path.ID) + "/tick" }

func (t today) show(w http.ResponseWriter, r *http.Request) error {
	x := t.begin(r)
	x.d.Weekday, x.d.Path, x.d.Tries = (int(x.d.Now.Weekday())+6)%7, t.paths != nil, t.exercises != nil
	if x.v.Zone != "" {
		x.d.Hello = partOfDay(x.d.Now.Hour())
	}
	for _, part := range []func() error{x.steps, x.review, x.read, x.try, x.own, x.rhythm, x.heads, x.side} {
		if err := part(); err != nil {
			return err
		}
	}
	for _, c := range x.d.Plan {
		if c.Done {
			x.d.Did++
		} else {
			x.d.Left += c.Minutes
		}
	}
	if x.d.First == nil {
		if err := x.offer(); err != nil {
			return err
		}
	}
	return t.web.Show(w, r, "today", x.d)
}

// begin starts the work for the page.
func (t today) begin(r *http.Request) *daily {
	x := &daily{today: t, r: r, v: access.From(r.Context()), now: time.Now()}
	x.d.Now = x.now.In(x.v.Location())
	x.start = day.Of(x.d.Now).Start(x.v.Location())
	return x
}

// after says what a person got today, and gives the button for the next line of their plan. A session of cards ends with it.
func (t today) after(r *http.Request) (got, next template.HTML, err error) {
	x := t.begin(r)
	for _, part := range []func() error{x.steps, x.review, x.read, x.try} {
		if err := part(); err != nil {
			return "", "", err
		}
	}
	if t.known != nil {
		if _, err := x.moved(x.start); err != nil {
			return "", "", err
		}
	}
	if len(x.d.Heads) > 0 {
		if got, err = t.web.Part(r, "got", x.d.Heads); err != nil {
			return "", "", err
		}
	}
	var open []task
	for _, c := range x.d.Plan {
		if !c.Done && c.Kind != "cards" {
			open = append(open, c)
		}
	}
	next, err = t.web.Part(r, "next", open[:min(len(open), 1)])
	return got, next, err
}

// offer adds books for a person who has no next step.
func (x *daily) offer() (err error) {
	if len(x.d.Plan) > 0 || x.d.All > 0 {
		x.d.Next, err = x.books.Next(x.r)
		return err
	}
	d, err := x.first(x.reader)
	x.d.Start = &d
	return err
}

func partOfDay(hour int) string {
	switch {
	case hour < 4 || hour >= 18:
		return "evening"
	case hour < 12:
		return "morning"
	}
	return "afternoon"
}

// daily makes the page of one person for one day.
type daily struct {
	today
	r     *http.Request
	v     access.Viewer
	now   time.Time
	start time.Time // of the day
	d     todayData

	reader libraryweb.Reader
	done   []progress.Done // the sections that they read, the last one first
	last   *libraryweb.Step
	ticks  []task
}

// steps finds the next step and the other ones. The order of the reasons is the order of the page: what the person began today, their paths, the chapters that they read with a group, the books that they read, their list, and the chapters of their other groups.
func (x *daily) steps() (err error) {
	ctx := x.r.Context()
	if x.reader, err = x.books.Reader(x.r); err != nil {
		return err
	}
	if x.known != nil {
		if x.done, err = x.known.Sections(ctx, x.v); err != nil {
			return err
		}
	}
	var all []choice // with only what they are from
	add := func(why string, p *path.Path, things ...ref.Ref) {
		for _, thing := range things {
			all = append(all, choice{Step: libraryweb.Step{Of: thing}, Why: why, Path: p})
		}
	}
	begun, err := x.begun(ctx)
	if err != nil {
		return err
	}
	add("begun", nil, begun...)
	paths, err := x.ways(ctx)
	if err != nil {
		return err
	}
	for i := range paths {
		if p := &paths[i]; p.Next.Ref.Kind != "" {
			add("path", p, p.Next.Ref)
		} else {
			x.ticks = append(x.ticks, task{Kind: "own", Name: template.HTML(template.HTMLEscapeString(p.Next.Note)), Path: p}) //nolint:gosec // it is escaped
		}
	}
	ours, theirs, err := x.shared(ctx)
	if err != nil {
		return err
	}
	all = append(all, ours...)
	add("book", nil, x.reader.Books()...)
	if x.wanted != nil {
		list, can, err := x.ready(ctx)
		if err != nil {
			return err
		}
		if add("list", nil, can...); len(all)+len(theirs) == 0 {
			add("chosen", nil, list...) // they chose these things, so it is no reason to show nothing
		}
	}
	all = append(all, theirs...)
	var things []ref.Ref
	for _, c := range all {
		things = append(things, c.Of)
	}
	if len(x.done) > 0 && !x.done[0].At.Before(x.start) {
		things = append(things, x.done[0].Section)
	}
	steps, err := x.reader.Steps(things)
	if err != nil {
		return err
	}
	found := make(map[ref.Ref]libraryweb.Step, len(steps))
	for _, s := range steps {
		found[s.Of] = s
	}
	if len(x.done) > 0 {
		if s, ok := found[x.done[0].Section]; ok {
			x.last = &s
		}
	}
	var can []choice
	seen := map[string]bool{}
	for _, c := range all {
		s, ok := found[c.Of]
		// The person did all that the site can see of this step, or the books do not have it, so only a tick ends it.
		if c.Path != nil && (!ok || s.Done && c.Path.Next.Rule == path.ByHand) {
			if err := x.byHand(ctx, c.Path); err != nil {
				return err
			}
			continue
		}
		if !ok || seen[s.URL] || s.Done && s.Kind == ref.Section {
			continue
		}
		seen[s.URL], c.Step = true, s
		can = append(can, c)
	}
	if len(can) > 0 {
		x.d.First, x.d.Others = &can[0], can[1:min(len(can), 1+otherSteps)]
		return nil
	}
	return nil
}

// shared returns the next section of the chapter that each group of the person reads. The first list has the groups where the person takes part: they show their place, or they read something of the chapter.
func (x *daily) shared(ctx context.Context) (ours, theirs []choice, err error) {
	if x.groups == nil {
		return nil, nil, nil
	}
	list, err := x.groups.Sights(ctx, x.v)
	if err != nil {
		return nil, nil, err
	}
	now := day.Of(x.d.Now)
	list = slices.DeleteFunc(list, func(g group.Sight) bool { return g.Until != 0 && g.Until < now })
	slices.SortStableFunc(list, func(a, b group.Sight) int {
		// A goal without a day is after the ones with a day.
		if (a.Until == 0) != (b.Until == 0) {
			return cmp.Compare(b.Until, a.Until)
		}
		return cmp.Compare(a.Until, b.Until)
	})
	read := make(map[ref.Ref]bool, len(x.done))
	for _, d := range x.done {
		read[d.Section] = true
	}
	for _, g := range list[:min(len(list), mostShared)] {
		c, ok, err := x.reader.Chapter(g.Thing)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		next, part := ref.Ref{}, g.Shows
		for _, s := range c.Steps {
			if read[s.Ref()] {
				part = true
			} else if next.IsZero() {
				next = s.Ref()
			}
		}
		if next.IsZero() {
			continue
		}
		s := choice{Step: libraryweb.Step{Of: next}, Why: "group", Group: g.Name}
		if part {
			ours = append(ours, s)
		} else {
			theirs = append(theirs, s)
		}
	}
	return ours, theirs, nil
}

// ready returns the first things on the list of the person, and the ones of them that they know enough for.
func (x *daily) ready(ctx context.Context) (all, can []ref.Ref, err error) {
	list, err := x.wanted.List(ctx, x.v)
	if err != nil {
		return nil, nil, err
	}
	for _, i := range list {
		if len(all) < mostWanted && i.Object.Kind != "" {
			all = append(all, i.Object)
		}
	}
	if x.needs == nil || len(all) == 0 {
		return all, all, nil
	}
	needs, err := x.needs(ctx, all)
	can = slices.DeleteFunc(slices.Clone(all), func(thing ref.Ref) bool {
		n, ok := needs[thing]
		return ok && !n.Is()
	})
	return all, can, err
}

// byHand adds a step of a path that has a thing, and that only the person can say that they did.
func (x *daily) byHand(ctx context.Context, p *path.Path) error {
	cards, err := x.cards(ctx, []ref.Ref{p.Next.Ref})
	c := cards[p.Next.Ref]
	x.ticks = append(x.ticks, task{Kind: "own", URL: c.URL, Name: template.HTML(template.HTMLEscapeString(c.Heading())), Path: p}) //nolint:gosec // it is escaped
	return err
}

// begun returns the sections that the person wrote in today. A site does not store which pages somebody opened, so a mark or a note is how it knows.
func (x *daily) begun(ctx context.Context) (list []ref.Ref, err error) {
	if x.notes == nil {
		return nil, nil
	}
	notes, err := x.notes.Notes(ctx, x.v, 0)
	for _, n := range notes.Notes {
		if n.Saved.Before(x.start) {
			break
		}
		if n.Place != nil && n.Place.Ref.Kind == ref.Section && n.Kind != note.Understood && !slices.Contains(list, n.Place.Ref) {
			list = append(list, n.Place.Ref)
		}
	}
	return list, err
}

// ways returns the paths of the person and the plans of their groups that have a next step. A path with a date comes first.
func (x *daily) ways(ctx context.Context) ([]path.Path, error) {
	if x.paths == nil {
		return nil, nil
	}
	list, err := x.paths.Active(ctx, x.v)
	if err != nil {
		return nil, err
	}
	plans, err := x.paths.Plans(ctx, x.v)
	list = slices.DeleteFunc(append(list, plans...), func(p path.Path) bool { return p.Next == nil })
	slices.SortStableFunc(list, func(a, b path.Path) int {
		return cmp.Compare(cmp.Or(a.Next.Due, "9999"), cmp.Or(b.Next.Due, "9999"))
	})
	return list, err
}

// review adds the cards of the day.
func (x *daily) review() error {
	if x.deck == nil {
		return nil
	}
	plan, err := x.deck.Plan(x.r.Context(), x.v, time.Time{})
	if err != nil {
		return err
	}
	switch c := (task{Kind: "cards", URL: "/review", More: plan.Done > 0}); {
	case len(plan.Cards) > 0:
		c.N, c.Minutes = len(plan.Cards), plan.Minutes
		x.d.Plan = append(x.d.Plan, c)
	case plan.Done > 0:
		c.N, c.Right, c.Done = plan.Done, plan.Right, true
		x.d.Plan = append(x.d.Plan, c)
	}
	return nil
}

// read adds the section of the day: the one that the person read, or the next one.
func (x *daily) read() error {
	n := 0
	for _, d := range x.done {
		if !d.At.Before(x.start) {
			n++
		}
	}
	line := func(s libraryweb.Step) task {
		return task{Kind: "step", N: n, Step: s.Kind, URL: s.URL, Number: s.Number, Name: s.Name.HTML, Under: s.Cover.Title}
	}
	switch {
	case x.last != nil:
		c := line(*x.last)
		c.Done = true
		x.d.Plan = append(x.d.Plan, c)
	case x.d.First != nil:
		c := line(x.d.First.Step)
		c.Minutes = x.d.First.Minutes
		x.d.Plan = append(x.d.Plan, c)
	}
	return nil
}

// try adds the exercises of the day: the ones that the person began, the ones that were wrong, and the ones for the sections of the last days.
func (x *daily) try() error {
	if x.exercises == nil {
		return nil
	}
	ctx := x.r.Context()
	tries, err := x.exercises.Between(ctx, x.v, x.start, x.now.Add(time.Second))
	if err != nil {
		return err
	}
	did := map[ref.Ref]practice.Verdict{} // the last one of today
	for _, a := range tries {
		did[a.Exercise] = a.Verdict
	}
	c := task{Kind: "tries", N: len(did), Done: true, More: len(did) > 0}
	for _, verdict := range did {
		if verdict == practice.Right {
			c.Right++
		}
	}
	if c.N < dayTries {
		list, err := x.untried(ctx)
		if err != nil {
			return err
		}
		list = slices.DeleteFunc(list, func(e ref.Ref) bool {
			_, today := did[e]
			return today || x.d.First != nil && x.d.First.URL == libraryweb.Item(e)
		})
		if list = list[:min(len(list), dayTries-c.N)]; len(list) > 0 {
			cards, err := x.cards(ctx, list[:1])
			if err != nil {
				return err
			}
			e := cards[list[0]]
			c.Done, c.N, c.Minutes = false, len(list), len(list)*tryMinutes
			c.URL, c.Under = libraryweb.Item(e.Ref), template.HTML(template.HTMLEscapeString(e.Heading())) //nolint:gosec // it is escaped
			if e.Subtitle != "" {
				c.Under += template.HTML(" · " + template.HTMLEscapeString(e.Subtitle)) //nolint:gosec // it is escaped
			}
		}
	}
	if c.N > 0 {
		x.d.Plan = append(x.d.Plan, c)
	}
	return nil
}

// tryMinutes is how long an exercise takes in the plan.
const tryMinutes = 5

func (x *daily) untried(ctx context.Context) (list []ref.Ref, err error) {
	for _, find := range []func(context.Context, access.Viewer) ([]practice.Attempt, error){x.exercises.Open, x.exercises.Again} {
		some, err := x.tried(ctx, find)
		if err != nil {
			return nil, err
		}
		list = append(list, some...)
	}
	var read []ref.Ref
	for _, d := range x.done {
		if len(read) < recentReads && x.now.Sub(d.At) < lately {
			read = append(read, d.Section)
		}
	}
	if len(list) < dayTries && len(read) > 0 {
		some, err := x.reader.Exercises(read)
		if err != nil {
			return nil, err
		}
		for _, e := range some {
			if !slices.Contains(list, e) {
				list = append(list, e)
			}
		}
	}
	// An exercise that the books do not have any more is not there.
	cards, err := x.cards(ctx, list)
	return slices.DeleteFunc(list, func(e ref.Ref) bool { return cards[e].URL == "" }), err
}

// own adds the steps that the person does outside the site.
func (x *daily) own() error {
	x.d.Plan = append(x.d.Plan, x.ticks[:min(len(x.ticks), ownToday)]...)
	return nil
}

func (x *daily) rhythm() error {
	if x.days == nil {
		return nil
	}
	s, err := x.days.Get(x.r.Context(), x.v)
	if err != nil || s.All == 0 {
		return err
	}
	x.d.Rhythm = &s
	for i := range 7 {
		here := s.Today.Monday() + day.Day(i)
		x.d.Week = append(x.d.Week, weekday{i, slices.Contains(s.Days, here), here == s.Today})
	}
	return nil
}

// heads adds the concepts of the last days, and the ones that were wrong.
func (x *daily) heads() error {
	if x.known == nil {
		return nil
	}
	ctx, since := x.r.Context(), x.now.Add(-lately)
	all, err := x.moved(since)
	if err != nil {
		return err
	}
	x.d.All = all
	wrong, err := x.wrong(ctx, since)
	if err != nil {
		return err
	}
	cards, err := x.cards(ctx, wrong)
	for _, c := range wrong {
		if card := cards[c]; card.URL != "" {
			x.d.Wrong = append(x.d.Wrong, card)
		}
	}
	return err
}

// moved adds the concepts whose state changed after a time, and returns how many the person knows something of.
func (x *daily) moved(since time.Time) (int, error) {
	ctx := x.r.Context()
	all, err := x.known.All(ctx, x.v)
	if err != nil {
		return 0, err
	}
	var refs []ref.Ref
	tiles := map[ref.Ref]int{}
	for _, c := range all {
		if len(refs) < newConcepts && c.Since.After(since) && c.State > progress.Fresh && !c.OnlySaid {
			refs, tiles[c.Ref] = append(refs, c.Ref), int(min(c.State, progress.Known))
		}
	}
	cards, err := x.cards(ctx, refs)
	for _, c := range refs {
		if card := cards[c]; card.URL != "" {
			x.d.Heads = append(x.d.Heads, head{card, tiles[c]})
		}
	}
	return len(all), err
}

// wrong returns the concepts whose last result was wrong.
func (x *daily) wrong(ctx context.Context, since time.Time) (out []ref.Ref, err error) {
	list, err := x.known.Wrong(ctx, x.v, since)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	facts, err := x.known.Some(ctx, x.v, list...)
	for _, c := range list {
		if e := facts[c].Evidence; len(out) < wrongNames && len(e) > 0 && e[len(e)-1].Score == progress.Wrong {
			out = append(out, c)
		}
	}
	return out, err
}

// side adds the groups of the person, the meetings of the day, and one older sentence of the person. It is another one each day.
func (x *daily) side() (err error) {
	if x.meetings != nil {
		if x.d.Meetings, _, err = x.meetings(x.r); err != nil {
			return err
		}
	}
	if x.circles != nil {
		if x.d.Groups, err = x.circles(x.r); err != nil {
			return err
		}
	}
	if x.notes == nil {
		return nil
	}
	ctx := x.r.Context()
	old, err := x.notes.Find(ctx, x.v, note.Filter{Kinds: []note.Kind{note.Understood}}, id.At(x.start.Add(-lately)))
	if err != nil || len(old.Notes) == 0 {
		return err
	}
	x.d.Once = &old.Notes[int(day.Of(x.d.Now))%len(old.Notes)]
	if p := x.d.Once.Place; p != nil {
		cards, err := x.cards(ctx, []ref.Ref{p.Ref})
		x.d.About = cards[p.Ref]
		return err
	}
	return nil
}

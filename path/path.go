// Package path has the way of a person to a goal: steps in an order, with what is done.
//
// A step is a section, a book, a concept, an exercise or an article, or only some words. The service does not know what a person learned. It asks the program about that, so a step is done as soon as the person read the section, wherever they read it. A path is a proposal, and nothing is closed because a step is open.
//
// A path is private until its author makes it public. Nobody follows the path of another person: they copy it, and then it is theirs.
package path

import (
	"context"
	"embed"
	"encoding/json/v2"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// The limits.
const (
	MaxTitle = 120  // characters
	MaxWhy   = 500  // characters
	MaxNote  = 500  // characters
	MaxSteps = 2000 // in one path
	MaxGoals = 10
	MaxPaths = 200 // of one person
)

// Rule says when a step is done.
type Rule string

// The rules. A tick by the person makes each step done, so a person can also leave one out.
const (
	ByHand    Rule = "hand"      // only a tick
	Read      Rule = "read"      // the person read the section, or all sections of the book
	Practised Rule = "practised" // the person worked with the concept, or solved the exercise at least in part
	Known     Rule = "known"     // the person can use the concept
)

// Rules returns the rules that a thing can have, the usual one first. It is empty for a thing that cannot be a step.
func Rules(thing ref.Ref) []Rule {
	switch thing.Kind {
	case "":
		return []Rule{ByHand}
	case ref.Section, ref.Volume:
		return []Rule{Read, ByHand}
	case ref.Concept:
		return []Rule{Practised, Known, ByHand}
	case ref.Exercise:
		return []Rule{Practised, ByHand}
	case ref.Article:
		return []Rule{ByHand}
	}
	return nil
}

// Step is one step of a path.
type Step struct {
	ID   int     `json:"id"`            // it stays when the step moves. It is 0 for a new step
	Ref  ref.Ref `json:"ref,omitzero"`  // empty for a step that has only words
	Note string  `json:"note,omitzero"` // the words of the author, as "skip the second proof"
	Due  Date    `json:"due,omitzero"`
	Rule Rule    `json:"rule,omitzero"` // empty for the usual one

	Done   bool `json:"done,omitzero"`   // for the person who reads the path
	Ticked bool `json:"ticked,omitzero"` // it is done because of a tick
}

// Date is a day as 2027-03-01, or empty.
type Date string

// Time returns the start of the day in UTC. It is zero for an empty date.
func (d Date) Time() time.Time {
	t, _ := time.Parse(time.DateOnly, string(d))
	return t
}

// Path is a way to a goal.
type Path struct {
	ID      id.ID         `json:"id"`
	Author  access.Person `json:"author,omitzero"`  // absent for the plan of a group
	Channel id.ID         `json:"channel,omitzero"` // the channel of a group that the path is the plan of
	Place   *Channel      `json:"-"`                // the same channel with its name. It is nil for a path of a person
	May     May           `json:"may"`              // what the person who reads the path can do
	Public  bool          `json:"public"`
	Title   string        `json:"title"`
	Why     string        `json:"why,omitzero"`
	Goals   []ref.Ref     `json:"goals"`
	Steps   []Step        `json:"steps,omitempty"` // absent in a list
	Size    int           `json:"size"`            // the number of steps
	Done    int           `json:"done"`            // the steps that the person who reads the path did
	Next    *Step         `json:"next,omitempty"`  // the first step that they did not do
	Source  id.ID         `json:"source,omitzero"` // the path that this one is a copy of
	Version int           `json:"version"`         // send it back with a change
	Changed time.Time     `json:"changed"`
	Away    time.Time     `json:"away,omitzero"` // the author put it away
	Hidden  bool          `json:"hidden,omitzero"`
}

// Mine says whether the path belongs to a viewer.
func (p Path) Mine(v access.Viewer) bool { return v.SignedIn() && p.Author.ID == v.User }

// Finished says that all steps are done.
func (p Path) Finished() bool { return p.Size > 0 && p.Done == p.Size }

// Change has the changes of a path. A field that is nil stays as it is.
type Change struct {
	Title  *string    `json:"title,omitempty"`
	Why    *string    `json:"why,omitempty"`
	Goals  *[]ref.Ref `json:"goals,omitempty"`
	Steps  *[]Step    `json:"steps,omitempty"` // all steps in the new order. A step that is not there leaves the path
	Public *bool      `json:"public,omitempty"`
	Away   *bool      `json:"away,omitempty"`

	// Channel makes the new path the plan of a channel. A path cannot get another channel later.
	Channel id.ID `json:"channel,omitzero"`

	// Version is the version that the change starts from. When there is a later one, the change gives errs.Conflict. The number 0 takes the last version, and it is not good with Steps.
	Version int `json:"version,omitzero"`
}

// Way is a proposal of steps for some goals.
type Way struct {
	Goals []ref.Ref `json:"goals"` // with the names that they have now
	Steps []Step    `json:"steps"`
	Books int       `json:"books"` // how many volumes the steps are from

	Concepts int `json:"concepts"` // all concepts on the way, with the goals
	Known    int `json:"known"`    // the ones that the person knows already
}

// Options has what the service needs from the program.
type Options struct {
	// People has the authors. It is necessary.
	People access.People

	// Current returns the current names of things. An old name leads to the new one, and a thing that is gone is absent. Without it, all names stay as they are.
	Current func(ctx context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Done says which steps a person did by their rules. It gets only steps with a rule that is not ByHand. Without it, only a tick makes a step done.
	Done func(ctx context.Context, v access.Viewer, steps []Step) (map[Task]bool, error)

	// Way finds the steps for some goals. With before, a goal that is a book also gets what a reader of the book has to know first. It gives errs.NotFound when a goal does not exist. Without it, there are only paths by hand.
	Way func(ctx context.Context, v access.Viewer, before bool, goals ...ref.Ref) (Way, error)

	// MayWrite returns an error for a person whom a moderator stopped. It is asked before a path is public. Without it, everybody may publish.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Channels returns a channel for a plan as a viewer sees it. A channel that does not exist has no rights. Without it, there are only the paths of people.
	Channels func(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error)

	// Pace is the speed of a person. Each change uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Task is a thing with the rule that says when it is done.
type Task struct {
	Ref  ref.Ref
	Rule Rule
}

// Task returns the task of a step.
func (s Step) Task() Task { return Task{s.Ref, s.Rule} }

// Service has all actions on paths.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.People == nil {
		return nil, errs.New(errs.Internal, "path: the options need People")
	}
	if opt.Current == nil {
		opt.Current = func(_ context.Context, things ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
			out := map[ref.Ref]ref.Ref{}
			for _, r := range things {
				out[r] = r
			}
			return out, nil
		}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 60, Burst: 120}
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt}, nil
}

// Name returns "path".
func (s *Service) Name() string { return "path" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to have a path")
	errGone   = errs.New(errs.NotFound, "this path does not exist, or you cannot see it")
	errOther  = errs.New(errs.Conflict, "this path changed in the meantime. Load the page again")
)

type row struct {
	ID     id.ID
	Author id.ID
	access.Audience
	Title   string
	Why     string
	Goals   string
	Steps   string
	Size    int
	Next    int
	Source  id.ID
	Version int
	Changed time.Time
	Away    time.Time
	Hidden  bool
	Channel id.ID

	place *Channel // it is only there after the service asked for the channel
}

const columns = "t.id, t.author, t.aud, t.aud_id, t.title, t.why, t.goals, t.steps, t.size, t.next, t.source, t.version, t.changed, t.away, t.hidden, t.channel"

// kept is a step in the table.
type kept struct {
	ID   int     `json:"id"`
	Ref  ref.Ref `json:"ref,omitzero"`
	Note string  `json:"note,omitzero"`
	Due  Date    `json:"due,omitzero"`
	Rule Rule    `json:"rule"`
}

func (a row) steps() ([]Step, error) {
	var list []kept
	err := json.Unmarshal([]byte(a.Steps), &list)
	out := make([]Step, len(list))
	for i, k := range list {
		out[i] = Step{ID: k.ID, Ref: k.Ref, Note: k.Note, Due: k.Due, Rule: k.Rule}
	}
	return out, err
}

func (a *row) keep(steps []Step) error {
	list := make([]kept, len(steps))
	for i, k := range steps {
		list[i] = kept{k.ID, k.Ref, k.Note, k.Due, k.Rule}
	}
	b, err := json.Marshal(list)
	a.Steps, a.Size = string(b), len(list)
	return err
}

func (a row) path(author access.Person) (Path, error) {
	p := Path{ID: a.ID, Author: author, Channel: a.Channel, Place: a.place, Public: a.Level == access.Public || a.Hidden, Title: a.Title, Why: a.Why, Goals: []ref.Ref{}, Size: a.Size, Source: a.Source, Version: a.Version, Changed: a.Changed, Away: a.Away, Hidden: a.Hidden}
	return p, json.Unmarshal([]byte(a.Goals), &p.Goals)
}

// one makes a text one line without spaces around it.
func one(text string) string { return strings.Join(strings.Fields(strings.ToValidUTF8(text, "")), " ") }

func limit(field, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return errs.Field(field, "this text has at most %d characters, and yours has %d", most, n)
	}
	return nil
}

// goals checks the goals, and gives them the names that they have now.
func (s *Service) goals(ctx context.Context, list []ref.Ref) (string, error) {
	if len(list) > MaxGoals {
		return "", errs.Field("goals", "a path has at most %d goals", MaxGoals)
	}
	now, err := s.opt.Current(ctx, list...)
	if err != nil {
		return "", err
	}
	out := []ref.Ref{}
	for _, r := range list {
		if r.Kind != ref.Concept && r.Kind != ref.Volume && r.Kind != ref.Section {
			return "", errs.Field("goals", "a goal is a concept, a section or a book")
		}
		x, ok := now[r]
		if !ok {
			return "", errs.Field("goals", "there is nothing with the name %s", r)
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// check makes the steps of a change ready. The result has a number for each step, and next is the first free number after it. The steps before the change can be things that are gone.
func (s *Service) check(ctx context.Context, before, steps []Step, next int) ([]Step, int, error) {
	if len(steps) > MaxSteps {
		return nil, 0, errs.Field("steps", "a path has at most %d steps. Choose a goal that is nearer", MaxSteps)
	}
	old, seen, used := map[int]ref.Ref{}, map[ref.Ref]bool{}, map[int]bool{}
	for _, k := range before {
		old[k.ID] = k.Ref
	}
	var refs []ref.Ref
	for _, k := range steps {
		if !k.Ref.IsZero() {
			refs = append(refs, k.Ref)
		}
	}
	now, err := s.opt.Current(ctx, refs...)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Step, len(steps))
	for i, k := range steps {
		k.Note, k.Done, k.Ticked = one(k.Note), false, false
		if err := limit("note", k.Note, MaxNote); err != nil {
			return nil, 0, err
		}
		if k.Due != "" && k.Due.Time().IsZero() {
			return nil, 0, errs.Field("due", "write the day as 2027-03-01")
		}
		rules := Rules(k.Ref)
		switch {
		case k.Ref.IsZero() && k.Note == "":
			return nil, 0, errs.Field("note", "a step has a thing to learn, or some words")
		case rules == nil:
			return nil, 0, errs.Field("ref", "a step is a section, a book, a concept, an exercise or an article")
		case k.Rule == "":
			k.Rule = rules[0]
		case !slices.Contains(rules, k.Rule):
			return nil, 0, errs.Field("rule", "a step of this kind cannot have this rule")
		}
		was, known := old[k.ID]
		if k.ID != 0 && (!known || used[k.ID]) {
			return nil, 0, errs.Field("steps", "the path has no step %d, or it is there two times", k.ID)
		}
		if !k.Ref.IsZero() {
			if x, ok := now[k.Ref]; ok {
				k.Ref = x
			} else if was != k.Ref || k.ID == 0 {
				return nil, 0, errs.Field("ref", "there is nothing with the name %s", k.Ref)
			}
			if seen[k.Ref] {
				return nil, 0, errs.Field("ref", "this step is in the path already")
			}
			seen[k.Ref] = true
		}
		if k.ID == 0 {
			k.ID = next
			next++
		}
		used[k.ID] = true
		out[i] = k
	}
	return out, next, nil
}

// texts checks the title and the reason.
func texts(title, why string) (string, string, error) {
	title, why = one(title), one(why)
	if title == "" {
		return "", "", errs.Field("title", "give the path a title")
	}
	err := limit("title", title, MaxTitle)
	if err == nil {
		err = limit("why", why, MaxWhy)
	}
	return title, why, err
}

// Make makes a path. The change needs a title.
func (s *Service) Make(ctx context.Context, v access.Viewer, c Change) (Path, error) {
	return s.make(ctx, v, c, 0)
}

func (s *Service) make(ctx context.Context, v access.Viewer, c Change, source id.ID) (Path, error) {
	if !v.SignedIn() {
		return Path{}, errSignIn
	}
	a := row{ID: s.opt.IDs.Next(), Author: v.User, Goals: "[]", Next: 1, Source: source, Version: 1, Changed: s.now()}
	var steps []Step
	if c.Steps != nil {
		// A step of a new path cannot have a number yet.
		steps = slices.Clone(*c.Steps)
		for i := range steps {
			steps[i].ID = 0
		}
	}
	c.Steps = &steps
	if c.Channel != 0 {
		place, err := s.planner(ctx, v, c.Channel)
		if err != nil {
			return Path{}, err
		}
		a.Author, a.Channel, a.Audience, a.place = 0, place.ID, place.Audience, &place
	}
	if c.Title == nil {
		c.Title = new("")
	}
	if err := s.apply(ctx, v, &a, c); err != nil {
		return Path{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Path{}, err
	}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := room(tx, a); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO path_path (id, author, aud, aud_id, title, why, goals, steps, size, next, source, version, changed, away, hidden, channel) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			a.ID, a.Author, a.Level, a.Space, a.Title, a.Why, a.Goals, a.Steps, a.Size, a.Next, a.Source, a.Version, a.Changed, a.Away, a.Hidden, a.Channel); err != nil {
			return err
		}
		return s.event(tx, "path.made", a, v.User)
	})
	if err == nil && a.Channel != 0 {
		err = s.settle(ctx, v, a)
	}
	if err != nil {
		return Path{}, err
	}
	return s.Get(ctx, v, a.ID)
}

// room returns an error when there is no place for a new path.
func room(tx *db.Tx, a row) error {
	if a.Channel != 0 {
		some, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM path_path WHERE channel > 0 AND channel = ?)", a.Channel)
		if err == nil && some {
			err = errOnePlan
		}
		return err
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM path_path WHERE author = ?", a.Author)
	if err == nil && n >= MaxPaths {
		err = errs.New(errs.Conflict, "you have %d paths, and that is the most. Delete one that you do not need", n)
	}
	return err
}

// apply puts a change into a row.
func (s *Service) apply(ctx context.Context, v access.Viewer, a *row, c Change) (err error) {
	switch {
	case a.Channel == 0:
	case c.Public != nil && *c.Public:
		return errs.Field("public", "the channel says who can read its plan")
	case c.Away != nil && *c.Away:
		return errs.Field("away", "nobody can put away the plan of a group. You can delete it")
	}
	if c.Channel != a.Channel && c.Channel != 0 {
		return errs.Field("channel", "a path cannot go to another channel. Make a copy of it there")
	}
	title, why := a.Title, a.Why
	if c.Title != nil {
		title = *c.Title
	}
	if c.Why != nil {
		why = *c.Why
	}
	if a.Title, a.Why, err = texts(title, why); err != nil {
		return err
	}
	if c.Goals != nil {
		if a.Goals, err = s.goals(ctx, *c.Goals); err != nil {
			return err
		}
	}
	if c.Steps != nil {
		var before []Step
		if a.Steps != "" {
			if before, err = a.steps(); err != nil {
				return err
			}
		}
		steps, next, err := s.check(ctx, before, *c.Steps, a.Next)
		if err != nil {
			return err
		}
		a.Next = next
		if err := a.keep(steps); err != nil {
			return err
		}
	}
	// The author cannot change who sees a path that a moderator hid. For a plan, only Shift changes it.
	if c.Public != nil && !a.Hidden && a.Channel == 0 {
		if a.Audience = (access.Audience{}); *c.Public {
			a.Audience = access.Everybody
		}
	}
	if c.Away != nil && *c.Away == a.Away.IsZero() {
		if a.Away = (time.Time{}); *c.Away {
			a.Away = s.now()
		}
	}
	// Other people read each word of a public path and of a plan, so a person who may not write cannot change one.
	if (a.Level == access.Public || a.Channel != 0) && s.opt.MayWrite != nil {
		return s.opt.MayWrite(ctx, v)
	}
	return nil
}

// event tells the other features about a change. For the plan of a group, there is no author.
func (s *Service) event(tx *db.Tx, kind string, a row, actor id.ID) error {
	var about []ref.Ref
	if err := json.Unmarshal([]byte(a.Goals), &about); err != nil {
		return err
	}
	return event.Append(tx, event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Path, a.ID), About: about, Author: a.Author, Audience: a.Audience, At: s.now()}, nil)
}

// own reads a path of the viewer, or the plan of any group. For a plan, the caller has to ask the channel.
func own(tx *db.Tx, v access.Viewer, path id.ID) (row, error) {
	a, err := tx.One[row]("SELECT "+columns+" FROM path_path t WHERE t.id = ? AND (t.author = ? OR t.channel > 0)", path, v.User)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return a, err
}

// mine reads a path that the viewer has, on their own or with a group.
func (s *Service) mine(ctx context.Context, v access.Viewer, path id.ID) (a row, err error) {
	if !v.SignedIn() {
		return a, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		a, err = own(tx, v, path)
		return err
	})
	if err != nil {
		return a, err
	}
	list, err := s.placed(ctx, v, []row{a})
	if err == nil && len(list) == 0 {
		err = errGone
	}
	if err != nil {
		return a, err
	}
	return list[0], nil
}

// changeable reads a path that the viewer can change.
func (s *Service) changeable(ctx context.Context, v access.Viewer, path id.ID) (row, error) {
	a, err := s.mine(ctx, v, path)
	if err == nil && !a.may(v).Edit {
		err = errNoPlan
	}
	return a, err
}

// Change changes a path of the viewer, or the plan of a group where they can do that.
func (s *Service) Change(ctx context.Context, v access.Viewer, path id.ID, c Change) (Path, error) {
	if c.Steps != nil && c.Version == 0 {
		return Path{}, errs.Field("version", "send the version of the path that you changed")
	}
	a, err := s.changeable(ctx, v, path)
	if err != nil {
		return Path{}, err
	}
	was := a.Version
	if c.Version != 0 && c.Version != was {
		return Path{}, errOther
	}
	if err := s.apply(ctx, v, &a, c); err != nil {
		return Path{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Path{}, err
	}
	a.Version, a.Changed = was+1, s.now()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		// The hidden column can change without a new version, and it must be the same for the audience to be right. Only Shift changes the audience of a plan.
		n, err := tx.Exec("UPDATE path_path SET aud = CASE WHEN channel > 0 THEN aud ELSE ? END, aud_id = CASE WHEN channel > 0 THEN aud_id ELSE ? END, title = ?, why = ?, goals = ?, steps = ?, size = ?, next = ?, version = ?, changed = ?, away = ? WHERE id = ? AND version = ? AND hidden = ?",
			a.Level, a.Space, a.Title, a.Why, a.Goals, a.Steps, a.Size, a.Next, a.Version, a.Changed, a.Away, a.ID, was, a.Hidden)
		if err != nil {
			return err
		}
		if n == 0 {
			return errOther
		}
		return s.event(tx, "path.changed", a, v.User)
	})
	if err != nil {
		return Path{}, err
	}
	return s.Get(ctx, v, path)
}

// Take makes a new path from one that the viewer can read, and the copy remembers where it comes from. With the channel 0 it is a private path of the viewer, and it has no days. Otherwise it is the plan of the channel, and it keeps the days when the viewer copies their own path.
func (s *Service) Take(ctx context.Context, v access.Viewer, path, channel id.ID) (Path, error) {
	if !v.SignedIn() {
		return Path{}, errSignIn
	}
	p, err := s.Get(ctx, v, path)
	if err != nil {
		return Path{}, err
	}
	things := make([]ref.Ref, 0, len(p.Steps)+len(p.Goals))
	for _, k := range p.Steps {
		things = append(things, k.Ref)
	}
	things = append(things, p.Goals...)
	now, err := s.opt.Current(ctx, slices.DeleteFunc(things, ref.Ref.IsZero)...)
	if err != nil {
		return Path{}, err
	}
	gone := func(r ref.Ref) bool { _, ok := now[r]; return !ok && !r.IsZero() }
	steps := slices.DeleteFunc(p.Steps, func(k Step) bool { return gone(k.Ref) })
	for i := range steps {
		if channel == 0 || !p.Mine(v) {
			steps[i].Due = ""
		}
	}
	goals := slices.DeleteFunc(p.Goals, gone)
	return s.make(ctx, v, Change{Title: &p.Title, Why: &p.Why, Goals: &goals, Steps: &steps, Channel: channel}, p.ID)
}

// Tick says that the viewer did a step, or that they leave it out. With done false, it takes the tick away. A step that is done by its rule stays done.
func (s *Service) Tick(ctx context.Context, v access.Viewer, path id.ID, step int, done bool) error {
	if _, err := s.mine(ctx, v, path); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		a, err := own(tx, v, path)
		if err != nil {
			return err
		}
		steps, err := a.steps()
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(steps, func(k Step) bool { return k.ID == step }) {
			return errs.New(errs.NotFound, "the path has no step %d", step)
		}
		if done {
			_, err = tx.Exec("INSERT INTO path_tick (person, path, step, at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING", v.User, path, step, s.now())
		} else {
			_, err = tx.Exec("DELETE FROM path_tick WHERE person = ? AND path = ? AND step = ?", v.User, path, step)
		}
		return err
	})
}

// Delete deletes a path of the viewer, or the plan of a group where they can change it. The copies that other people made stay.
func (s *Service) Delete(ctx context.Context, v access.Viewer, path id.ID) error {
	if _, err := s.changeable(ctx, v, path); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		a, err := own(tx, v, path)
		if err != nil {
			return err
		}
		return s.remove(tx, a, v.User)
	})
}

// remove deletes a path. The reader of the event path.deleted deletes the ticks, because the plan of a large group has many.
func (s *Service) remove(tx *db.Tx, a row, actor id.ID) error {
	if _, err := tx.Exec("DELETE FROM path_path WHERE id = ?", a.ID); err != nil {
		return err
	}
	return s.event(tx, "path.deleted", a, actor)
}

// Way finds the steps for some goals, and does not store them.
func (s *Service) Way(ctx context.Context, v access.Viewer, before bool, goals ...ref.Ref) (Way, error) {
	if s.opt.Way == nil {
		return Way{}, errs.New(errs.Off, "this site cannot find a path to a goal")
	}
	if len(goals) == 0 || len(goals) > MaxGoals {
		return Way{}, errs.Field("goals", "choose from 1 to %d goals", MaxGoals)
	}
	w, err := s.opt.Way(ctx, v, before, goals...)
	if err != nil {
		return Way{}, err
	}
	for i := range w.Steps {
		if k := &w.Steps[i]; k.Rule == "" {
			k.Rule = Rules(k.Ref)[0]
		}
	}
	return w, s.mark(ctx, v, w.Steps)
}

// Package rhythm has the days on which a person worked, and the number of days in a week that they want.
//
// A day counts when the person read a section, tried an exercise, wrote a note of some length, or answered five cards. The page of a site and the time on it do not count. The goal is for a week and not for a day, so one free day breaks nothing, and a person can have a pause. After a week without work, the weeks before still count. Nobody else sees the days, only the members of a group to which the person shows them.
package rhythm

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/day"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	// Cards is how many answers to cards make a day of work.
	Cards = 5
	// Letters is how many characters a note needs to make a day of work.
	Letters = 100
	// Weeks is how many weeks State.Days has.
	Weeks = 26

	// LeastGoal and MostGoal are the limits of a goal. One day in a week is no rhythm.
	LeastGoal = 2
	MostGoal  = 7

	// MostPause is the largest number of weeks in a pause.
	MostPause = 12

	usualGoal = 3
	pauseBack = 8  // so many weeks after a holiday, a person can still say that it was one
	pauseOn   = 26 // so many weeks before
)

// Act is a piece of work of a person.
type Act struct {
	At   time.Time
	Card bool // it is one answer to a card, and Cards of them make a day
}

// Options has what the service needs from the program.
type Options struct {
	// Viewer returns what a person may read, with their time zone. The error has the kind NotFound when the person is not here any more. It is necessary.
	Viewer func(ctx context.Context, person id.ID) (access.Viewer, error)

	// Acts returns the work of a person in a time. The end of the time is not in it, and the order is not important. It is necessary.
	Acts func(ctx context.Context, v access.Viewer, from, to time.Time) ([]Act, error)

	// Kinds has the kinds of the events after which a day can count, as "practice.done". The service then asks Acts for the day of the event.
	Kinds []string

	// Pace is the speed of a person. Each change uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	Now func() time.Time
}

// Service has all actions on the rhythm of a person.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Viewer == nil || opt.Acts == nil {
		return nil, errs.New(errs.Internal, "rhythm: the options need Viewer and Acts")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 60, Burst: 120}
	}
	return &Service{d, opt}, nil
}

// Name returns "rhythm".
func (s *Service) Name() string { return "rhythm" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

var errSignIn = errs.New(errs.SignIn, "sign in to keep your days")

func (s *Service) may(v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.opt.Pace.Person(v.User, 1)
}

// Subscribe learns from the work of people.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("rhythm", append([]string{"account.erased"}, s.opt.Kinds...), s.hear)
}

// hear gets an event. It only says that somebody worked on a day, and the acts of the day say whether it counts. So an event that comes twice or late does no harm.
func (s *Service) hear(ctx context.Context, e event.Event) error {
	if e.Kind == "account.erased" {
		// An event can come here after the data of the person is gone, so delete it once more.
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Erase(tx, e.Author) })
	}
	v, err := s.opt.Viewer(ctx, e.Author)
	if errs.KindOf(err) == errs.NotFound {
		return nil
	}
	if err != nil || v.Zone == "" {
		return err // without a zone nobody knows the day. The first event with a zone counts all days
	}
	begun, err := s.begin(ctx, v)
	if err != nil || begun {
		return err
	}
	x := day.Of(e.At.In(v.Location()))
	var there int
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		there, err = tx.One[int]("SELECT COUNT(*) FROM rhythm_day WHERE person = ? AND day = ?", v.User, x)
		return err
	})
	if err != nil || there > 0 {
		return err
	}
	acts, err := s.opt.Acts(ctx, v, x.Start(v.Location()), (x + 1).Start(v.Location()))
	if err != nil {
		return err
	}
	return s.keep(ctx, v.User, false, count(acts, v.Location())...)
}

// count returns the days with enough work, in order.
func count(acts []Act, where *time.Location) (list []day.Day) {
	cards := map[day.Day]int{}
	for _, a := range acts {
		x := day.Of(a.At.In(where))
		if a.Card {
			cards[x]++
		} else {
			cards[x] = Cards
		}
	}
	for x, n := range cards {
		if n >= Cards {
			list = append(list, x)
		}
	}
	slices.Sort(list)
	return list
}

// begin counts the days before the first event of a person. It reports whether it did so.
func (s *Service) begin(ctx context.Context, v access.Viewer) (bool, error) {
	var there int
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		there, err = tx.One[int]("SELECT COUNT(*) FROM rhythm_goal WHERE person = ? AND week = 0", v.User)
		return err
	})
	if err != nil || there > 0 {
		return false, err
	}
	list, err := s.past(ctx, v)
	if err != nil {
		return false, err
	}
	return true, s.keep(ctx, v.User, true, list...)
}

func (s *Service) past(ctx context.Context, v access.Viewer) ([]day.Day, error) {
	acts, err := s.opt.Acts(ctx, v, time.Time{}, s.opt.Now().Add(time.Hour))
	return count(acts, v.Location()), err
}

func (s *Service) keep(ctx context.Context, person id.ID, first bool, list ...day.Day) error {
	if len(list) == 0 && !first {
		return nil
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		for _, x := range list {
			if _, err := tx.Exec("INSERT INTO rhythm_day (person, day) VALUES (?, ?) ON CONFLICT DO NOTHING", person, x); err != nil {
				return err
			}
		}
		if !first {
			return nil
		}
		_, err := tx.Exec("INSERT INTO rhythm_goal (person, week, days) VALUES (?, 0, ?) ON CONFLICT DO NOTHING", person, usualGoal)
		return err
	})
}

// Get returns the rhythm of the viewer.
func (s *Service) Get(ctx context.Context, v access.Viewer) (State, error) {
	if !v.SignedIn() {
		return State{}, errSignIn
	}
	var days, pauses []day.Day
	var goals []goal
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if days, err = tx.All[day.Day]("SELECT day FROM rhythm_day WHERE person = ? ORDER BY day", v.User); err != nil {
			return err
		}
		if goals, err = tx.All[goal]("SELECT week, days FROM rhythm_goal WHERE person = ? ORDER BY week", v.User); err != nil {
			return err
		}
		pauses, err = tx.All[day.Day]("SELECT week FROM rhythm_pause WHERE person = ? ORDER BY week", v.User)
		return err
	})
	// Before the first event, or without a zone, the days are not stored yet.
	if err == nil && (v.Zone == "" || len(goals) == 0 || goals[0].Week != 0) {
		days, err = s.past(ctx, v)
	}
	return judge(day.Of(s.opt.Now().In(v.Location())), days, goals, pauses), err
}

// Together returns the days on which some people worked, from the first day to the last one. It asks nobody, so the caller gives only people who let the viewer see it. The days of a person without a time zone are absent.
func (s *Service) Together(ctx context.Context, people []id.ID, first, last day.Day) (map[id.ID][]day.Day, error) {
	out := map[id.ID][]day.Day{}
	if len(people) == 0 {
		return out, nil
	}
	type one struct {
		Person id.ID
		Day    day.Day
	}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[one]("SELECT person, day FROM rhythm_day WHERE person {{in ids}} AND day >= ? AND day <= ? ORDER BY day", db.List(people), first, last)
		for _, x := range list {
			out[x.Person] = append(out[x.Person], x.Day)
		}
		return err
	})
	return out, err
}

// SetGoal says on how many days in a week the viewer wants to work. It is for this week and the next ones, and the weeks before keep the goal that they had.
func (s *Service) SetGoal(ctx context.Context, v access.Viewer, days int) (State, error) {
	if days < LeastGoal || days > MostGoal {
		return State{}, errs.Field("days", "choose from %d to %d days", LeastGoal, MostGoal)
	}
	return s.change(ctx, v, func(tx *db.Tx, week day.Day) error {
		_, err := tx.Exec("INSERT INTO rhythm_goal (person, week, days) VALUES (?, ?, ?) ON CONFLICT (person, week) DO UPDATE SET days = excluded.days", v.User, week, days)
		return err
	})
}

// Pause says that the viewer does not work in some weeks, from the week of a day. The weeks can be over already. A pause does not break the weeks in a row, and work in it still counts.
func (s *Service) Pause(ctx context.Context, v access.Viewer, from day.Day, weeks int) (State, error) {
	if weeks < 1 || weeks > MostPause {
		return State{}, errs.Field("weeks", "a pause has 1 to %d weeks", MostPause)
	}
	return s.change(ctx, v, func(tx *db.Tx, week day.Day) error {
		first := from.Monday()
		if first < week-7*pauseBack || first > week+7*pauseOn {
			return errs.Field("from", "a pause begins at most %d weeks back and %d weeks ahead", pauseBack, pauseOn)
		}
		for i := range day.Day(weeks) {
			if _, err := tx.Exec("INSERT INTO rhythm_pause (person, week) VALUES (?, ?) ON CONFLICT DO NOTHING", v.User, first+7*i); err != nil {
				return err
			}
		}
		return nil
	})
}

// Resume takes back the pause that has the week of a day. Without such a pause it changes nothing.
func (s *Service) Resume(ctx context.Context, v access.Viewer, in day.Day) (State, error) {
	return s.change(ctx, v, func(tx *db.Tx, _ day.Day) error {
		weeks, err := tx.All[day.Day]("SELECT week FROM rhythm_pause WHERE person = ? ORDER BY week", v.User)
		if err != nil {
			return err
		}
		for _, p := range join(weeks) {
			if p.From > in || p.last() < in.Monday() {
				continue
			}
			if _, err := tx.Exec("DELETE FROM rhythm_pause WHERE person = ? AND week >= ? AND week <= ?", v.User, p.From, p.last()); err != nil {
				return err
			}
		}
		return nil
	})
}

// change runs fn with the Monday of this week, and returns the new state.
func (s *Service) change(ctx context.Context, v access.Viewer, fn func(tx *db.Tx, week day.Day) error) (State, error) {
	if err := s.may(v); err != nil {
		return State{}, err
	}
	week := day.Of(s.opt.Now().In(v.Location())).Monday()
	if err := s.db.Write(ctx, func(tx *db.Tx) error { return fn(tx, week) }); err != nil {
		return State{}, err
	}
	return s.Get(ctx, v)
}

// Export writes the days, the goals and the pauses.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	var out struct {
		Days   []day.Day `json:"days"`
		Goals  []goal    `json:"goals"`
		Pauses []day.Day `json:"pauses"` // the first days of the weeks
	}
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if out.Days, err = tx.All[day.Day]("SELECT day FROM rhythm_day WHERE person = ? ORDER BY day", person); err != nil {
			return err
		}
		if out.Goals, err = tx.All[goal]("SELECT week, days FROM rhythm_goal WHERE person = ? AND week > 0 ORDER BY week", person); err != nil {
			return err
		}
		out.Pauses, err = tx.All[day.Day]("SELECT week FROM rhythm_pause WHERE person = ? ORDER BY week", person)
		return err
	})
	if err != nil {
		return err
	}
	return f.JSON("rhythm.json", out)
}

// Erase deletes everything about a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{"DELETE FROM rhythm_day WHERE person = ?", "DELETE FROM rhythm_goal WHERE person = ?", "DELETE FROM rhythm_pause WHERE person = ?"} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

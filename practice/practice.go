// Package practice has the work of a person on exercises: a try, a hint, the solution, and what the person says about the result.
//
// The order is always the same. A person writes something, or says that the work is on paper, and only then the solution opens beside it. A person who wants to see the solution first can do that, and the try says so. Everything is private to the person, and there are no points.
package practice

import (
	"context"
	"embed"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// MaxText is the largest number of characters in the text of an attempt.
const MaxText = 20_000

// Exercise is what the service needs to know of an exercise.
type Exercise struct {
	Ref  ref.Ref // with the name that it has now
	Hint bool    // the content has a hint

	// Solution says that the content has a solution, or a short answer.
	Solution bool
}

// Options has what the service needs from the program.
type Options struct {
	// Find looks for an exercise. An old name leads to the exercise with its new name. It gives errs.NotFound when there is none. It is necessary.
	Find func(ctx context.Context, exercise ref.Ref) (Exercise, error)

	// Names gives the current and the old names of exercises, each with the reference from the call that it belongs to. Without it, the attempts under an old name are only on the list of all attempts until the person tries the exercise again.
	Names func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Cards gives the title and the address of a reference in a text. Without it, a reference shows its own words.
	Cards ref.Lookup

	// Subject is the subject of a label in a text that does not name one, as "math".
	Subject string

	// Math shows the formulas. Without it, they show their source.
	Math doc.Math

	// Pace is the speed of a person. Each change uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on attempts.
type Service struct {
	db      *db.DB
	opt     Options
	profile doc.Profile
	html    doc.Renderer
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Find == nil {
		return nil, errs.New(errs.Internal, "practice: the options need Find")
	}
	if opt.Names == nil {
		opt.Names = func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
			out := map[ref.Ref]ref.Ref{}
			for _, r := range refs {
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
	return &Service{db: d, opt: opt, profile: doc.Note.In(opt.Subject), html: doc.Renderer{Math: opt.Math}}, nil
}

// Name returns "practice".
func (s *Service) Name() string { return "practice" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

// Verdict is what the person says about their own work, after they saw the solution.
type Verdict string

// The verdicts.
const (
	Right Verdict = "right"
	Part  Verdict = "part" // right in part
	Wrong Verdict = "wrong"
)

// Attempt is one try at an exercise.
type Attempt struct {
	ID       id.ID     `json:"id"`
	Exercise ref.Ref   `json:"exercise"`
	Text     string    `json:"text,omitzero"`
	Version  int       `json:"version"` // of the text, from 1. Send it back with a change
	Hint     bool      `json:"hint,omitzero"`
	Paper    bool      `json:"paper,omitzero"`  // the work is on paper
	Looked   bool      `json:"looked,omitzero"` // the person opened the solution before a try. There is no verdict then
	Verdict  Verdict   `json:"verdict,omitzero"`
	At       time.Time `json:"at"`
	Finished time.Time `json:"finished,omitzero"` // the text does not change after this time, and the solution is open
	Ended    time.Time `json:"ended,omitzero"`    // the time of the verdict
}

// List is a part of the attempts of a person, the newest first.
type List struct {
	Attempts []Attempt
	Next     id.ID // give it to the next call. It is zero at the end
}

type row struct {
	ID       id.ID
	Person   id.ID
	Exercise ref.Ref
	Body     string
	Version  int
	Hint     bool
	Paper    bool
	Looked   bool
	Verdict  Verdict
	Finished time.Time
	Ended    time.Time
}

const columns = "t.id, t.person, t.exercise, t.body, t.version, t.hint, t.paper, t.looked, t.verdict, t.finished, t.ended"

func (a row) attempt() Attempt {
	return Attempt{ID: a.ID, Exercise: a.Exercise, Text: a.Body, Version: a.Version, Hint: a.Hint, Paper: a.Paper, Looked: a.Looked, Verdict: a.Verdict, At: a.ID.Time(), Finished: a.Finished, Ended: a.Ended}
}

// Action is what a person does with an exercise, together with saving the text.
type Action string

// The actions. Each of the last three finishes the work and opens the solution. An exercise with no solution has them too, and the person says how it went without one.
const (
	Save    Action = ""
	Hint    Action = "hint"
	Compare Action = "compare" // the text is the solution of the person
	Paper   Action = "paper"   // the solution of the person is on paper
	Look    Action = "look"    // the person wants to see the solution with no try
)

// Step is one change of the open attempt.
type Step struct {
	Text *string `json:"text,omitempty"` // nil when the text does not change

	// Version is the version of the text that the person started from. When another device saved the text after it, the step gives errs.Conflict. The number 0 means that the person saw no attempt.
	Version int `json:"version,omitzero"`

	Do Action `json:"do,omitzero"`
}

var (
	errSignIn = errs.New(errs.SignIn, "sign in to practise")
	errGone   = errs.New(errs.NotFound, "this attempt does not exist, or you cannot see it")
	errOther  = errs.New(errs.Conflict, "you changed this text on another device. Look at both texts, and save again")
	errDone   = errs.New(errs.Conflict, "you finished this attempt already, so its text does not change")
)

// lines makes all ends of lines the same.
var lines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")

func clean(text string) (string, error) {
	text = lines.Replace(strings.ToValidUTF8(text, ""))
	if n := utf8.RuneCountInString(text); n > MaxText {
		return "", errs.Field("text", "a solution has at most %d characters, and this one has %d", MaxText, n)
	}
	return text, nil
}

// Exercise returns what the service knows of an exercise.
func (s *Service) Exercise(ctx context.Context, exercise ref.Ref) (Exercise, error) {
	return s.opt.Find(ctx, exercise)
}

// Do changes the open attempt at an exercise. It starts an attempt when there is none.
func (s *Service) Do(ctx context.Context, v access.Viewer, exercise ref.Ref, step Step) (Attempt, error) {
	if !v.SignedIn() {
		return Attempt{}, errSignIn
	}
	if !slices.Contains([]Action{Save, Hint, Compare, Paper, Look}, step.Do) {
		return Attempt{}, errs.Field("do", "choose one of these: hint, compare, paper, look")
	}
	text := ""
	if step.Text != nil {
		var err error
		if text, err = clean(*step.Text); err != nil {
			return Attempt{}, err
		}
	}
	x, err := s.opt.Find(ctx, exercise)
	if err != nil {
		return Attempt{}, err
	}
	if step.Do == Hint && !x.Hint {
		return Attempt{}, errs.New(errs.NotFound, "this exercise has no hint")
	}
	_, names, err := s.names(ctx, x.Ref)
	if err != nil {
		return Attempt{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Attempt{}, err
	}
	var a row
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		// The attempts follow the exercise to its new name. An open one stays where it is when the person began again under the new name.
		if len(names) > 1 {
			if _, err := tx.Exec("UPDATE practice_attempt SET exercise = ? WHERE person = ? AND exercise {{in texts}} AND exercise <> ? AND ended > 0", x.Ref, v.User, db.List(names), x.Ref); err != nil {
				return err
			}
		}
		a, err = tx.One[row]("SELECT "+columns+" FROM practice_attempt t WHERE t.person = ? AND t.exercise {{in texts}} AND t.ended = 0 ORDER BY t.id DESC LIMIT 1", v.User, db.List(names))
		begin := errs.KindOf(err) == errs.NotFound
		if err != nil && !begin {
			return err
		}
		if begin {
			if step.Do == Save && strings.TrimSpace(text) == "" {
				return errs.Field("text", "write something first")
			}
			a = row{ID: s.opt.IDs.Next(), Person: v.User, Exercise: x.Ref}
		}
		if step.Text != nil && text != a.Body {
			switch {
			case !a.Finished.IsZero():
				return errDone
			case !begin && step.Version != a.Version:
				return errOther
			}
			a.Body = text
			a.Version++
		}
		if err := s.apply(&a, step.Do); err != nil {
			return err
		}
		if begin {
			a.Version = 1
			// Two devices can begin at the same moment. The index lets only one of them in.
			n, err := tx.Exec("INSERT INTO practice_attempt (id, person, exercise, body, version, hint, paper, looked, verdict, finished, ended) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?) ON CONFLICT DO NOTHING",
				a.ID, a.Person, a.Exercise, a.Body, a.Version, a.Hint, a.Paper, a.Looked, a.Finished, a.Ended)
			if err == nil && n == 0 {
				err = errOther
			}
			if err != nil {
				return err
			}
		} else if _, err := tx.Exec("UPDATE practice_attempt SET body = ?, version = ?, hint = ?, paper = ?, looked = ?, finished = ?, ended = ? WHERE id = ?", a.Body, a.Version, a.Hint, a.Paper, a.Looked, a.Finished, a.Ended, a.ID); err != nil {
			return err
		}
		if a.Looked && step.Do == Look {
			return done(tx, a)
		}
		return nil
	})
	return a.attempt(), err
}

// apply does an action. An action a second time changes nothing.
func (s *Service) apply(a *row, do Action) error {
	switch do {
	case Save:
		return nil
	case Hint:
		a.Hint = a.Hint || a.Finished.IsZero()
		return nil
	}
	if !a.Finished.IsZero() {
		return nil
	}
	if do == Compare && strings.TrimSpace(a.Body) == "" {
		return errs.Field("text", "write your solution first, or say that it is on paper")
	}
	a.Finished, a.Paper = s.now(), do == Paper
	if do == Look {
		// There is nothing to compare, so the attempt ends here.
		a.Looked, a.Ended = true, a.Finished
	}
	return nil
}

// Details is the data of the event practice.done.
type Details struct {
	Verdict Verdict `json:"verdict,omitzero"`
	Hint    bool    `json:"hint,omitzero"`
	Looked  bool    `json:"looked,omitzero"`
}

// done tells the other features about the result of an attempt. A new verdict on the same attempt is a new event with the same object.
func done(tx *db.Tx, a row) error {
	return event.Append(tx, event.Event{Kind: "practice.done", Actor: a.Person, Object: ref.Of(ref.Attempt, a.ID), About: []ref.Ref{a.Exercise}, Author: a.Person, At: a.Ended}, Details{a.Verdict, a.Hint, a.Looked})
}

// Judge says how an attempt went. The person can change it later, for example after a click on the wrong button. The time stays the one of the first verdict.
func (s *Service) Judge(ctx context.Context, v access.Viewer, attempt id.ID, verdict Verdict) (Attempt, error) {
	if verdict != Right && verdict != Part && verdict != Wrong {
		return Attempt{}, errs.Field("verdict", "choose one of these: right, part, wrong")
	}
	var a row
	err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
		if a, err = one(tx, v, attempt); err != nil {
			return err
		}
		switch {
		case a.Finished.IsZero():
			return errs.New(errs.Conflict, "finish your solution first")
		case a.Looked:
			return errs.New(errs.Conflict, "you opened the solution before a try, so there is no result. Try the exercise again")
		case a.Verdict == verdict:
			return nil
		}
		a.Verdict = verdict
		if a.Ended.IsZero() {
			a.Ended = s.now()
		}
		if _, err := tx.Exec("UPDATE practice_attempt SET verdict = ?, ended = ? WHERE id = ?", string(verdict), a.Ended, a.ID); err != nil {
			return err
		}
		return done(tx, a)
	})
	return a.attempt(), err
}

// Delete deletes an attempt. What another feature learned from it goes too.
func (s *Service) Delete(ctx context.Context, v access.Viewer, attempt id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		a, err := one(tx, v, attempt)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM practice_attempt WHERE id = ?", a.ID); err != nil {
			return err
		}
		return event.Append(tx, event.Event{Kind: "practice.deleted", Actor: a.Person, Object: ref.Of(ref.Attempt, a.ID), About: []ref.Ref{a.Exercise}, Author: a.Person}, nil)
	})
}

func one(tx *db.Tx, v access.Viewer, attempt id.ID) (row, error) {
	if !v.SignedIn() {
		return row{}, errSignIn
	}
	a, err := tx.One[row]("SELECT "+columns+" FROM practice_attempt t WHERE t.id = ? AND t.person = ?", attempt, v.User)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return a, err
}

// names returns the names of exercises as texts, and the exercise of each name.
func (s *Service) names(ctx context.Context, exercises ...ref.Ref) (map[ref.Ref]ref.Ref, []string, error) {
	all, err := s.opt.Names(ctx, exercises...)
	keys := make([]string, 0, len(all))
	for r := range all {
		keys = append(keys, r.String())
	}
	return all, keys, err
}

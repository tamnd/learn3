// Package progress has what a person read, and what shows that they know a concept.
//
// It keeps facts: a section that the person read, the result of an exercise, the answer to a card, and what the person says. Judge makes one of five states from the facts of a concept, so each state has its reasons, and the person can see them and take one away. Nobody else sees them. There are no points, and nothing is closed for a person because of a state.
package progress

import (
	"context"
	"embed"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

// Tie says that an exercise is about a concept.
type Tie struct {
	Concept ref.Ref
	Weight  float64 // Direct or Near
}

// Section is what the service needs to know of a section.
type Section struct {
	Ref      ref.Ref   // with the name that it has now
	Concepts []ref.Ref // what it defines
}

// Names gives the current and the old names of things, each with the reference from the call that it belongs to.
type Names func(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error)

// Options has what the service needs from the program.
type Options struct {
	// Section looks for a section. An old name leads to the section with its new name. It gives errs.NotFound when there is none. It is necessary.
	Section func(ctx context.Context, section ref.Ref) (Section, error)

	// Ties returns the concepts that an exercise is about. It gives errs.NotFound when there is no such exercise. It is necessary.
	Ties func(ctx context.Context, exercise ref.Ref) ([]Tie, error)

	// Current returns the current names of concepts. An old name leads to the new one, and a concept that is gone is absent. It is necessary.
	Current func(ctx context.Context, concepts ...ref.Ref) (map[ref.Ref]ref.Ref, error)

	// Names gives the old names of sections and concepts. Without it, what a person did under an old name does not count for the new one.
	Names Names

	// Pace is the speed of a person. Each change uses 1. The default is 60 in a minute, and 120 at once.
	Pace *pace.Limiter

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	Now func() time.Time
}

// Service has all actions on the progress of a person.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Section == nil || opt.Ties == nil || opt.Current == nil {
		return nil, errs.New(errs.Internal, "progress: the options need Section, Ties and Current")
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
	return &Service{db: d, opt: opt}, nil
}

// Name returns "progress".
func (s *Service) Name() string { return "progress" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// Now returns the time on the clock of the service.
func (s *Service) Now() time.Time { return s.opt.Now() }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var errSignIn = errs.New(errs.SignIn, "sign in to keep your progress")

func (s *Service) may(v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.opt.Pace.Person(v.User, 1)
}

type row struct {
	ID      id.ID
	Person  id.ID
	Concept ref.Ref
	Kind    Kind
	Source  ref.Ref
	About   ref.Ref
	Score   float64
	Weight  float64
	At      time.Time
}

func (r row) evidence() Evidence {
	return Evidence{r.ID, Fact{r.Kind, r.Source, r.About, r.Score, r.Weight, r.At}}
}

const columns = "id, person, concept, kind, source, about, score, weight, at"

// put stores a fact. A new fact from the same source takes the place of the old one.
func (s *Service) put(tx *db.Tx, person id.ID, concept ref.Ref, f Fact) error {
	_, err := tx.Exec("INSERT INTO progress_evidence ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (person, concept, source) DO UPDATE SET kind = excluded.kind, about = excluded.about, score = excluded.score, weight = excluded.weight, at = excluded.at",
		s.opt.IDs.Next(), person, concept, string(f.Kind), f.Source, f.About, f.Score, f.Weight, f.At)
	return err
}

// keys returns the names of things as texts, and the thing of each name.
func (s *Service) keys(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, []string, error) {
	all, err := s.opt.Names(ctx, refs...)
	keys := make([]string, 0, len(all))
	for r := range all {
		keys = append(keys, r.String())
	}
	return all, keys, err
}

// Finish says that a person read a section. The concepts of the section are not new to them any more. A second time changes nothing.
func (s *Service) Finish(ctx context.Context, v access.Viewer, section ref.Ref) error {
	if err := s.may(v); err != nil {
		return err
	}
	x, names, err := s.section(ctx, section)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM progress_read WHERE person = ? AND section {{in texts}}", v.User, db.List(names))
		if err != nil || n > 0 {
			return err
		}
		at := s.now()
		if _, err := tx.Exec("INSERT INTO progress_read (person, section, at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", v.User, x.Ref, at); err != nil {
			return err
		}
		for _, c := range x.Concepts {
			if err := s.put(tx, v.User, c, Fact{Read, x.Ref, x.Ref, Right, Direct, at}); err != nil {
				return err
			}
		}
		return event.Append(tx, event.Event{Kind: "progress.read", Actor: v.User, Object: x.Ref, About: x.Concepts, Author: v.User}, nil)
	})
}

// Undo takes back that a person read a section.
func (s *Service) Undo(ctx context.Context, v access.Viewer, section ref.Ref) error {
	if err := s.may(v); err != nil {
		return err
	}
	_, names, err := s.section(ctx, section)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM progress_read WHERE person = ? AND section {{in texts}}", v.User, db.List(names)); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM progress_evidence WHERE person = ? AND source {{in texts}}", v.User, db.List(names))
		return err
	})
}

func (s *Service) section(ctx context.Context, section ref.Ref) (Section, []string, error) {
	x, err := s.opt.Section(ctx, section)
	if err != nil {
		return x, nil, err
	}
	_, names, err := s.keys(ctx, x.Ref)
	return x, names, err
}

// Answer is what a person says about a concept.
type Answer string

// The answers.
const (
	Can     Answer = "can"  // I can do this
	Seen    Answer = "seen" // I have seen it
	Nothing Answer = "new"  // it is new to me. This takes an earlier answer back
)

// Say stores what a person says about a concept.
func (s *Service) Say(ctx context.Context, v access.Viewer, concept ref.Ref, answer Answer) error {
	return s.SayAll(ctx, v, []ref.Ref{concept}, answer)
}

// SayAll stores the same answer about some concepts, as the ones of a chapter. When one of them does not exist, it stores nothing.
func (s *Service) SayAll(ctx context.Context, v access.Viewer, concepts []ref.Ref, answer Answer) error {
	score, ok := map[Answer]float64{Can: Right, Seen: InPart, Nothing: Wrong}[answer]
	if !ok {
		return errs.Field("answer", "choose one of these: can, seen, new")
	}
	if err := s.may(v); err != nil {
		return err
	}
	list, err := s.concepts(ctx, concepts)
	if err != nil || len(list) == 0 {
		return err
	}
	_, names, err := s.keys(ctx, list...)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM progress_evidence WHERE person = ? AND concept {{in texts}} AND kind = ?", v.User, db.List(names), string(Said)); err != nil || answer == Nothing {
			return err
		}
		at := s.now()
		for _, c := range list {
			if err := s.put(tx, v.User, c, Fact{Said, c, ref.Ref{}, score, Direct, at}); err != nil {
				return err
			}
		}
		return nil
	})
}

// concepts returns the names that some concepts have now.
func (s *Service) concepts(ctx context.Context, list []ref.Ref) ([]ref.Ref, error) {
	now, err := s.opt.Current(ctx, list...)
	if err != nil {
		return nil, err
	}
	out := make([]ref.Ref, len(list))
	for i, x := range list {
		c, ok := now[x]
		if !ok || x.Kind != ref.Concept {
			return nil, errs.New(errs.NotFound, "there is no such concept")
		}
		out[i] = c
	}
	return out, nil
}

// Remove takes one piece of evidence away. The section stays in the list of what the person read, and the attempt stays too.
func (s *Service) Remove(ctx context.Context, v access.Viewer, evidence id.ID) error {
	if err := s.may(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("DELETE FROM progress_evidence WHERE id = ? AND person = ?", evidence, v.User)
		if err == nil && n == 0 {
			err = errs.New(errs.NotFound, "this does not count for you any more")
		}
		return err
	})
}

// Subscribe learns from the results of exercises.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("progress", []string{"practice.done", "practice.deleted", "review.done", "review.deleted", "proof.checked", "check.confirmed", "account.erased"}, s.hear)
}

// fact reads the result of an exercise, the answer to a card or the check of a proof from an event. The second result is false when there is none.
func fact(e event.Event) (f Fact, ok bool, err error) {
	if len(e.About) == 0 {
		return f, false, nil
	}
	f = Fact{Source: e.Object, About: e.About[0], At: e.At}
	switch e.Kind {
	case "practice.done":
		d, err := e.Decode[struct {
			Verdict string `json:"verdict"`
			Hint    bool   `json:"hint"`
			Looked  bool   `json:"looked"`
		}]()
		if err != nil {
			return f, false, err
		}
		f.Kind = Exercise
		f.Score, ok = map[string]float64{"right": Right, "part": InPart, "wrong": Wrong}[d.Verdict]
		if d.Hint {
			f.Score = min(f.Score, WithHint)
		}
		return f, ok && !d.Looked, nil
	case "review.done":
		d, err := e.Decode[struct {
			Grade string `json:"grade"`
		}]()
		if err != nil {
			return f, false, err
		}
		f.Kind = Card
		f.Score, ok = map[string]float64{"again": Wrong, "hard": WithHint, "good": Right, "easy": Right}[d.Grade]
		return f, ok, nil
	case "proof.checked":
		d, err := e.Decode[struct {
			Verdict string `json:"verdict"`
			Version int    `json:"version"`
			Hint    bool   `json:"hint"`
		}]()
		if err != nil {
			return f, false, err
		}
		// A proof that is not right says nothing here: its author gave their own verdict already.
		f.Kind, f.At = Peer, made(e)
		f.Score, ok = map[string]float64{"correct": Right, "gap": WithGap}[d.Verdict]
		if d.Hint || d.Version > 1 {
			f.Score = min(f.Score, WithHint)
		}
		return f, ok, nil
	case "check.confirmed":
		d, err := e.Decode[struct {
			Confirmed bool `json:"confirmed"`
		}]()
		f.Kind, f.At, f.Score = Peer, made(e), InPart
		return f, d.Confirmed, err
	}
	return f, false, nil
}

// made returns the time when the person wrote the proof or the check. The verdict can come days later, and the person did no work in these days.
func made(e event.Event) time.Time {
	if x, ok := e.Object.ID(); ok {
		return x.Time()
	}
	return e.At
}

// hear gets an event. A second time gives the same rows.
func (s *Service) hear(ctx context.Context, e event.Event) error {
	if e.Kind == "account.erased" {
		// The result of an exercise can come here after the data of the person is gone, so delete it once more.
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Erase(tx, e.Author) })
	}
	f, ok, err := fact(e)
	if err != nil {
		return err
	}
	var ties []Tie
	switch {
	case !ok:
	case f.About.Kind == ref.Concept:
		now, err := s.opt.Current(ctx, f.About)
		if err != nil {
			return err
		}
		if c, there := now[f.About]; there {
			ties = []Tie{{c, Direct}}
		}
	default:
		if ties, err = s.opt.Ties(ctx, f.About); err != nil && errs.KindOf(err) != errs.NotFound {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM progress_evidence WHERE person = ? AND source = ?", e.Author, e.Object); err != nil {
			return err
		}
		for _, t := range ties {
			f.Weight = t.Weight
			if err := s.put(tx, e.Author, t.Concept, f); err != nil {
				return err
			}
		}
		return nil
	})
}

// Evidence is a fact that the person can take away.
type Evidence struct {
	ID id.ID `json:"id"`
	Fact
}

// Concept is what a person knows of a concept.
type Concept struct {
	Ref   ref.Ref   `json:"ref"`
	State State     `json:"state"`
	Since time.Time `json:"since,omitzero"` // the state is this one
	First time.Time `json:"first,omitzero"` // the first evidence that is not a wrong answer

	OnlySaid bool       `json:"only_said,omitzero"` // nothing but the words of the person shows it, so they knew it before
	Evidence []Evidence `json:"evidence,omitempty"` // the newest first
}

// Get returns the state of a concept with its reasons.
func (s *Service) Get(ctx context.Context, v access.Viewer, concept ref.Ref) (Concept, error) {
	if !v.SignedIn() {
		return Concept{}, errSignIn
	}
	list, err := s.concepts(ctx, []ref.Ref{concept})
	if err != nil {
		return Concept{}, err
	}
	c := list[0]
	all, err := s.Some(ctx, v, c)
	out := all[c]
	out.Ref = c
	slices.Reverse(out.Evidence)
	return out, err
}

// States returns the states of concepts. A concept without evidence is absent, and for a visitor the result is empty.
func (s *Service) States(ctx context.Context, v access.Viewer, concepts ...ref.Ref) (map[ref.Ref]State, error) {
	out := map[ref.Ref]State{}
	if !v.SignedIn() || len(concepts) == 0 {
		return out, nil
	}
	all, err := s.Some(ctx, v, concepts...)
	for r, c := range all {
		out[r] = c.State
	}
	return out, err
}

func (s *Service) Some(ctx context.Context, v access.Viewer, concepts ...ref.Ref) (map[ref.Ref]Concept, error) {
	names, keys, err := s.keys(ctx, concepts...)
	if err != nil {
		return nil, err
	}
	list, err := s.rows(ctx, "person = ? AND concept {{in texts}} ORDER BY at, id", v.User, db.List(keys))
	return judge(list, names), err
}

// All returns the concepts of a person with evidence, the ones that changed last first. A concept that is not in the content any more is not there.
func (s *Service) All(ctx context.Context, v access.Viewer) ([]Concept, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.rows(ctx, "person = ? ORDER BY at, id", v.User)
	if err != nil {
		return nil, err
	}
	names := map[ref.Ref]ref.Ref{}
	for _, x := range list {
		names[x.Concept] = x.Concept
	}
	if names, err = s.opt.Current(ctx, slices.Collect(maps.Keys(names))...); err != nil {
		return nil, err
	}
	out := []Concept{}
	for _, c := range judge(list, names) {
		c.Evidence = nil
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Concept) int {
		if n := b.Since.Compare(a.Since); n != 0 {
			return n
		}
		return strings.Compare(a.Ref.String(), b.Ref.String())
	})
	return out, nil
}

// Wrong returns the concepts of the exercises and cards that a person had wrong since a time, the last one first. A later good result does not take a concept away.
func (s *Service) Wrong(ctx context.Context, v access.Viewer, since time.Time) ([]ref.Ref, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.rows(ctx, "person = ? AND at >= ? AND score = ? AND kind IN (?, ?) ORDER BY at DESC, id DESC", v.User, since, Wrong, string(Exercise), string(Card))
	if err != nil || len(list) == 0 {
		return nil, err
	}
	refs := make([]ref.Ref, len(list))
	for i, x := range list {
		refs[i] = x.Concept
	}
	now, err := s.opt.Current(ctx, refs...)
	var out []ref.Ref
	for _, r := range refs {
		if x, ok := now[r]; ok && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, err
}

// judge sorts the rows by concept. The names lead to the concept of each name.
func judge(list []row, names map[ref.Ref]ref.Ref) map[ref.Ref]Concept {
	out := map[ref.Ref]Concept{}
	for _, x := range list {
		if to, ok := names[x.Concept]; ok {
			c := out[to]
			c.Ref, c.Evidence = to, append(c.Evidence, x.evidence())
			out[to] = c
		}
	}
	for r, c := range out {
		facts := make([]Fact, len(c.Evidence))
		for i, e := range c.Evidence {
			facts[i] = e.Fact
			if e.Score > Wrong && (c.First.IsZero() || e.At.Before(c.First)) {
				c.First = e.At
			}
		}
		c.State, c.Since = Judge(facts)
		c.OnlySaid = !slices.ContainsFunc(facts, func(f Fact) bool { return f.Kind != Said })
		out[r] = c
	}
	return out
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row]("SELECT "+columns+" FROM progress_evidence WHERE "+where, args...)
		return err
	})
	return list, err
}

// Done is a section that a person read.
type Done struct {
	Section ref.Ref   `json:"section"`
	At      time.Time `json:"at"`
}

// Sections returns all sections that a person read, the last one first. A section can have a name from an old edition.
func (s *Service) Sections(ctx context.Context, v access.Viewer) ([]Done, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	return s.done(ctx, "person = ?", v.User)
}

// WhenRead returns the times when a person read some sections. A section that they did not read is absent, and for a visitor the result is empty.
func (s *Service) WhenRead(ctx context.Context, v access.Viewer, sections ...ref.Ref) (map[ref.Ref]time.Time, error) {
	out := map[ref.Ref]time.Time{}
	if !v.SignedIn() || len(sections) == 0 {
		return out, nil
	}
	names, keys, err := s.keys(ctx, sections...)
	if err != nil {
		return nil, err
	}
	list, err := s.done(ctx, "person = ? AND section {{in texts}}", v.User, db.List(keys))
	for _, d := range list {
		out[names[d.Section]] = d.At
	}
	return out, err
}

// Reached is a section that one of some people read.
type Reached struct {
	Person  id.ID
	Section ref.Ref
	At      time.Time
}

// Together returns which of some sections some people read, the last one first. It asks nobody, so the caller gives only people who let the viewer see it.
func (s *Service) Together(ctx context.Context, people []id.ID, sections ...ref.Ref) (list []Reached, err error) {
	if len(people) == 0 || len(sections) == 0 {
		return nil, nil
	}
	names, keys, err := s.keys(ctx, sections...)
	if err != nil {
		return nil, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Reached]("SELECT person, section, at FROM progress_read WHERE person {{in ids}} AND section {{in texts}} ORDER BY at DESC, section DESC", db.List(people), db.List(keys))
		return err
	})
	for i := range list {
		list[i].Section = names[list[i].Section]
	}
	return list, err
}

func (s *Service) done(ctx context.Context, where string, args ...any) (list []Done, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Done]("SELECT section, at FROM progress_read WHERE "+where+" ORDER BY at DESC, section", args...)
		return err
	})
	return list, err
}

// Export writes what a person read, and the evidence.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	read, err := s.done(ctx, "person = ?", person)
	if err != nil {
		return err
	}
	if err := f.JSON("sections.json", read); err != nil {
		return err
	}
	list, err := s.rows(ctx, "person = ? ORDER BY at, id", person)
	if err != nil {
		return err
	}
	type line struct {
		Concept ref.Ref `json:"concept"`
		Evidence
	}
	out := make([]line, len(list))
	for i, x := range list {
		out[i] = line{x.Concept, x.evidence()}
	}
	return f.JSON("evidence.json", out)
}

// Erase deletes everything about a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{"DELETE FROM progress_read WHERE person = ?", "DELETE FROM progress_evidence WHERE person = ?"} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

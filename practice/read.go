package practice

import (
	"context"
	"math"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	pageSize    = 30
	mostHistory = 50  // attempts at one exercise that a page can show
	mostAgain   = 100 // exercises on the list of Again
)

// Get returns one attempt with its text.
func (s *Service) Get(ctx context.Context, v access.Viewer, attempt id.ID) (Attempt, error) {
	var a row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		a, err = one(tx, v, attempt)
		return err
	})
	return a.attempt(), err
}

// History returns the attempts at an exercise with their texts, the newest first. An open attempt is the first one.
func (s *Service) History(ctx context.Context, v access.Viewer, exercise ref.Ref) (list []Attempt, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	_, names, err := s.names(ctx, exercise)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, "t.person = ? AND t.exercise {{in texts}} ORDER BY t.ended = 0 DESC, t.id DESC LIMIT ?", v.User, db.List(names), mostHistory)
}

func (s *Service) list(ctx context.Context, where string, args ...any) (list []Attempt, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list = []Attempt{}
		for a, err := range tx.Rows[row]("SELECT "+columns+" FROM practice_attempt t WHERE "+where, args...) {
			if err != nil {
				return err
			}
			list = append(list, a.attempt())
		}
		return nil
	})
	return list, err
}

// Recent returns the attempts at all exercises without their texts, the newest first. Give it the Next of the last call, or zero.
func (s *Service) Recent(ctx context.Context, v access.Viewer, before id.ID) (List, error) {
	if !v.SignedIn() {
		return List{}, errSignIn
	}
	if before == 0 {
		before = math.MaxInt64
	}
	list, err := s.list(ctx, "t.person = ? AND t.id < ? ORDER BY t.id DESC LIMIT ?", v.User, before, pageSize+1)
	out := List{Attempts: short(list)}
	if len(list) > pageSize {
		out.Attempts = out.Attempts[:pageSize]
		out.Next = out.Attempts[pageSize-1].ID
	}
	return out, err
}

func short(list []Attempt) []Attempt {
	for i := range list {
		list[i].Text = ""
	}
	return list
}

// Open returns the attempts that are not at their end, without their texts, the newest first.
func (s *Service) Open(ctx context.Context, v access.Viewer) ([]Attempt, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.list(ctx, "t.person = ? AND t.ended = 0 ORDER BY t.id DESC LIMIT ?", v.User, mostAgain)
	return short(list), err
}

// Again returns the last attempts at the exercises that a person did not solve yet, without their texts, the oldest first. An exercise with an open attempt is not there.
func (s *Service) Again(ctx context.Context, v access.Viewer) ([]Attempt, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.list(ctx, `t.person = ? AND t.ended > 0 AND t.verdict <> 'right' AND NOT EXISTS (
		SELECT 1 FROM practice_attempt n WHERE n.person = t.person AND n.exercise = t.exercise AND n.id > t.id) ORDER BY t.id LIMIT ?`, v.User, mostAgain)
	return short(list), err
}

// Between returns the tries that a person ended in a time without their texts, the oldest first. The end of the time is not in it. An attempt whose solution the person only looked at is no try.
func (s *Service) Between(ctx context.Context, v access.Viewer, from, to time.Time) ([]Attempt, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.list(ctx, "t.person = ? AND t.ended >= ? AND t.ended < ? AND t.ended > 0 AND t.looked = 0 ORDER BY t.ended, t.id", v.User, from, to)
	return short(list), err
}

// Tried says how many exercises a person tried, and how many of them they tried for the first time after a time. An old name of an exercise counts as another one.
func (s *Service) Tried(ctx context.Context, v access.Viewer, since time.Time) (all, fresh int, err error) {
	if !v.SignedIn() {
		return 0, 0, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		const first = "SELECT exercise FROM practice_attempt WHERE person = ? AND ended > 0 AND looked = 0 GROUP BY exercise"
		if all, err = tx.One[int]("SELECT COUNT(*) FROM ("+first+") x", v.User); err != nil {
			return err
		}
		fresh, err = tx.One[int]("SELECT COUNT(*) FROM ("+first+" HAVING MIN(ended) >= ?) x", v.User, since)
		return err
	})
	return all, fresh, err
}

// State says in one word where a person is with an exercise.
type State string

// The states. An exercise that the person never tried has none.
const (
	Started  State = "started"
	Seen     State = "seen" // the person opened the solution, and did not try again
	Solved   State = "right"
	InPart   State = "part"
	NotRight State = "wrong"
)

// State returns the state after an attempt.
func (a Attempt) State() State {
	switch {
	case a.Ended.IsZero():
		return Started
	case a.Looked:
		return Seen
	}
	return State(a.Verdict)
}

// States returns the states of exercises after the last attempt at each of them. An exercise with no attempt is absent. For a visitor the result is empty.
func (s *Service) States(ctx context.Context, v access.Viewer, exercises ...ref.Ref) (map[ref.Ref]State, error) {
	out := map[ref.Ref]State{}
	if !v.SignedIn() || len(exercises) == 0 {
		return out, nil
	}
	names, keys, err := s.names(ctx, exercises...)
	if err != nil {
		return nil, err
	}
	list, err := s.list(ctx, "t.person = ? AND t.exercise {{in texts}} ORDER BY t.id", v.User, db.List(keys))
	for _, a := range list {
		out[names[a.Exercise]] = a.State()
	}
	return out, err
}

// Opened says whether a person saw the solution of an exercise, so that a page can show a text that gives it away.
func (s *Service) Opened(ctx context.Context, v access.Viewer, exercises ...ref.Ref) (map[ref.Ref]bool, error) {
	out := map[ref.Ref]bool{}
	if !v.SignedIn() || len(exercises) == 0 {
		return out, nil
	}
	names, keys, err := s.names(ctx, exercises...)
	if err != nil {
		return nil, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[ref.Ref]("SELECT DISTINCT exercise FROM practice_attempt WHERE person = ? AND exercise {{in texts}} AND finished > 0", v.User, db.List(keys)) {
			if err != nil {
				return err
			}
			out[names[r]] = true
		}
		return nil
	})
	return out, err
}

// HTML makes the text of an attempt ready for a page.
func (s *Service) HTML(ctx context.Context, v access.Viewer, look doc.View, text string) (string, error) {
	if text == "" {
		return "", nil
	}
	d, _ := doc.Parse(text, s.profile)
	html, _ := s.html.Render(d)
	return html, doc.Finish(access.With(ctx, v), s.opt.Cards, look, &html)
}

// Export writes all attempts of a person.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	list, err := s.list(ctx, "t.person = ? ORDER BY t.id", person)
	if err != nil {
		return err
	}
	return f.JSON("attempts.json", list)
}

// Erase deletes all attempts of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM practice_attempt WHERE person = ?", person)
	return err
}

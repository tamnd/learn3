package review

import (
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"

	"github.com/tamnd/learn3/errs"
)

// Grade is the answer of a person to a card.
type Grade int

// The grades.
const (
	Again Grade = iota + 1 // they did not know it
	Hard                   // they knew it with much effort
	Good
	Easy
)

var gradeNames = []string{"again", "hard", "good", "easy"}

// ReadGrade reads the name of a grade, as "good".
func ReadGrade(name string) (Grade, error) {
	i := slices.Index(gradeNames, name)
	if i < 0 {
		return 0, errs.Field("grade", "choose one of these: again, hard, good, easy")
	}
	return Grade(i + 1), nil
}

// String returns the name.
func (g Grade) String() string {
	if g < Again || g > Easy {
		return ""
	}
	return gradeNames[g-1]
}

// MarshalJSON writes the name.
func (g Grade) MarshalJSON() ([]byte, error) { return json.Marshal(g.String()) }

// UnmarshalJSON reads the name.
func (g *Grade) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return err
	}
	x, err := ReadGrade(name)
	*g = x
	return err
}

// State says where a card is in the schedule.
type State int

// The states.
const (
	Fresh    State = iota // it has no answer yet
	Learning              // it comes back in some minutes
	Review                // it comes back after days
	Relearn               // the person forgot it, and it comes back in some minutes
)

var stateNames = []string{"new", "learning", "review", "relearning"}

// String returns the name.
func (s State) String() string { return stateNames[s] }

// MarshalJSON writes the name.
func (s State) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// UnmarshalJSON reads the name.
func (s *State) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return err
	}
	i := slices.Index(stateNames, name)
	if i < 0 {
		return errs.New(errs.Invalid, "there is no state with the name %s", name)
	}
	*s = State(i)
	return nil
}

// Memory is what the schedule knows of a card.
type Memory struct {
	State      State     `json:"state"`
	Stability  float64   `json:"stability,omitzero"`  // the days until the chance to remember it is 90 percent
	Difficulty float64   `json:"difficulty,omitzero"` // from 1 to 10
	Days       int       `json:"days,omitzero"`       // from the last answer to the next one
	Reps       int       `json:"reps"`                // all answers
	Lapses     int       `json:"lapses,omitzero"`     // how often the person forgot it
	Steps      int       `json:"steps,omitzero"`
	Last       time.Time `json:"last,omitzero"`
	Due        time.Time `json:"due,omitzero"` // zero for a new card
}

// Scheduler says when a card comes back.
type Scheduler interface {
	// Next returns the memory after an answer.
	Next(m Memory, at time.Time, g Grade) (Memory, error)

	// Recall returns the chance from 0 to 1 that the person knows the card at a time.
	Recall(m Memory, at time.Time) float64
}

// again is the time in minutes until a card comes back that the person did not know.
const again = 5

type schedule struct{ f *fsrs.FSRS }

// FSRS returns the scheduler FSRS-6 with its usual weights. A card comes back when the chance to remember it falls to 90 percent. A card that the person did not know comes back in the same session, and one that they knew does not.
func FSRS() Scheduler {
	p := fsrs.DefaultParam()
	p.EnableFuzz = true // so that cards from one day do not stay together
	p.LearningSteps, p.RelearningSteps = []float64{again}, []float64{again}
	return schedule{fsrs.NewFSRS(p)}
}

func (m Memory) card() fsrs.Card {
	return fsrs.Card{
		Due: m.Due, Stability: m.Stability, Difficulty: m.Difficulty, ScheduledDays: uint64(max(m.Days, 0)), Reps: uint64(max(m.Reps, 0)), Lapses: uint64(max(m.Lapses, 0)), //nolint:gosec // they are not below zero
		State: fsrs.State(m.State), LastReview: m.Last, RemainingSteps: m.Steps, //nolint:gosec // there are four states
	}
}

func (s schedule) Next(m Memory, at time.Time, g Grade) (Memory, error) {
	card := m.card()
	if m.State == Fresh {
		card.Due = at
	}
	x, err := s.f.Next(card, at, fsrs.Rating(g)) //nolint:gosec // there are four grades
	if err != nil {
		return m, err
	}
	c := x.Card
	return Memory{
		State: State(c.State), Stability: c.Stability, Difficulty: c.Difficulty, Days: int(c.ScheduledDays), Reps: int(c.Reps), Lapses: int(c.Lapses), Steps: c.RemainingSteps, //nolint:gosec // the numbers are small
		Last: at, Due: c.Due.UTC().Truncate(time.Millisecond),
	}, nil
}

func (s schedule) Recall(m Memory, at time.Time) float64 {
	r, err := s.f.Retrievability(m.card(), at)
	if err != nil {
		return 0
	}
	return r
}

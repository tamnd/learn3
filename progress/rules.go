package progress

import (
	"cmp"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/ref"
)

// State says how well a person knows a concept. A higher one is better, so two states can be compared.
type State int

// The states.
const (
	Fresh     State = iota // there is no evidence
	Met                    // the person read about it, or saw it before
	Practised              // the person worked with it
	Known                  // the person can use it
	Solid                  // the person can still use it after some weeks
)

var stateNames = []string{"new", "met", "practised", "known", "solid"}

// String returns the name of the state, as "known".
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

// Kind says where evidence comes from.
type Kind string

// The kinds of evidence.
const (
	Read     Kind = "read"     // a section that defines the concept
	Said     Kind = "said"     // the words of the person about themselves
	Exercise Kind = "exercise" // the result of an exercise
	Card     Kind = "card"     // the answer to a card
	Peer     Kind = "peer"     // the verdict of other people on a proof of the person, or a check of the person that others agree with
)

// The scores. An exercise or a card can have each number between them.
const (
	Wrong    = 0.0
	InPart   = 0.5
	WithGap  = 0.7  // a proof with a small gap
	WithHint = 0.75 // right, but the person opened the hint
	Right    = 1.0
)

// The weights of an exercise for a concept.
const (
	Direct = 1.0 // the content says that the exercise is about the concept
	Near   = 0.5 // the exercise uses a statement about the concept, or has its name
)

// The numbers of the rules. They are choices and not findings, so look at them again when many people use learn3.
const (
	practisedFrom = 0.5                 // the weight of all exercises with a right or partly right result
	knownFrom     = 1.5                 // the weight of the exercises with a right result
	apart         = 10 * time.Hour      // between two of them, so there is a night between most of them. The server does not know the day of the person
	solidAfter    = 21 * 24 * time.Hour // from Known to a right result that shows it again
)

// Fact is one piece of evidence.
type Fact struct {
	Kind   Kind      `json:"kind"`
	Source ref.Ref   `json:"source,omitzero"`
	About  ref.Ref   `json:"about,omitzero"` // the section or the exercise
	Score  float64   `json:"score"`
	Weight float64   `json:"weight"`
	At     time.Time `json:"at"`
}

// Judge returns the state that some evidence gives, and the time when it began. The order of the facts does not matter.
//
//   - Met: a section, a card, the words "I have seen it", or an exercise.
//   - Practised: the words "I can do this", or exercises that are right at least in part, with a weight of 0.5 together.
//   - Known: at least two exercises that are right, with a weight of 1.5 together and 10 hours between two of them. The last exercise is not wrong.
//   - Solid: Known, and an exercise or a card is right 21 days later or after that.
//
// The verdict of other people on a proof counts as a result of its exercise, and it never lowers a state. An exercise counts one time, also when the person did it more often. A wrong result moves Known and Solid back to Practised. Time alone changes nothing.
func Judge(facts []Fact) (state State, since time.Time) {
	facts = slices.Clone(facts)
	slices.SortStableFunc(facts, func(a, b Fact) int { return a.At.Compare(b.At) })
	reach := func(s State, at time.Time) {
		if s > state {
			state, since = s, at
		}
	}
	tried, solved := work{}, work{}
	for _, f := range facts {
		reach(Met, f.At)
		again := f.Score == Right && !f.At.Before(since.Add(solidAfter))
		switch {
		case f.Kind == Said && f.Score == Right:
			reach(Practised, f.At)
		case f.Kind == Card && again && state == Known:
			reach(Solid, f.At)
		case f.Kind == Exercise && f.Score == Wrong:
			if state > Practised {
				state, since = Practised, f.At
			}
		case f.Kind == Exercise, f.Kind == Peer && f.Score > Wrong:
			if tried.add(f); tried.weight() >= practisedFrom {
				reach(Practised, f.At)
			}
			if f.Score < Right {
				continue
			}
			solved.add(f)
			switch {
			case state == Known && again:
				reach(Solid, f.At)
			case solved.weight() >= knownFrom && solved.apart():
				reach(Known, f.At)
			}
		}
	}
	return state, since
}

// work has the facts of each exercise.
type work map[ref.Ref][]Fact

func (w work) add(f Fact) { w[f.About] = append(w[f.About], f) }

func (w work) weight() (sum float64) {
	for _, list := range w {
		sum += slices.MaxFunc(list, func(a, b Fact) int { return cmp.Compare(a.Weight, b.Weight) }).Weight
	}
	return sum
}

// apart says whether there are two different exercises with enough time between them.
func (w work) apart() bool {
	for x, first := range w {
		for y, last := range w {
			if x != y && last[len(last)-1].At.Sub(first[0].At) >= apart {
				return true
			}
		}
	}
	return false
}

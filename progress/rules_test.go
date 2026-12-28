package progress

import (
	"encoding/json/v2"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/tamnd/learn3/ref"
)

// Each rule has a row.
func TestJudge(t *testing.T) {
	day := func(n float64) time.Time {
		return time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC).Add(time.Duration(n * 24 * float64(time.Hour)))
	}
	x := func(name string, score, weight, at float64) Fact {
		return Fact{Exercise, ref.Ref{Kind: ref.Attempt, Key: name + day(at).String()}, ref.Ref{Kind: ref.Exercise, Key: "math/exr:" + name}, score, weight, day(at)}
	}
	read := func(at float64) Fact { return Fact{Kind: Read, Score: Right, Weight: Direct, At: day(at)} }
	said := func(score, at float64) Fact { return Fact{Kind: Said, Score: score, Weight: Direct, At: day(at)} }
	card := func(score, at float64) Fact { return Fact{Kind: Card, Score: score, Weight: Direct, At: day(at)} }
	peer := func(name string, score, at float64) Fact {
		f := x(name, score, Direct, at)
		f.Kind = Peer
		return f
	}
	known := []Fact{x("a", Right, Direct, 0), x("b", Right, Direct, 1)}
	with := func(more ...Fact) []Fact { return append(known[:2:2], more...) }

	for _, c := range []struct {
		name  string
		facts []Fact
		want  State
		since float64
	}{
		{"nothing", nil, Fresh, 0},
		{"a section", []Fact{read(3)}, Met, 3},
		{"seen it before", []Fact{said(InPart, 1)}, Met, 1},
		{"a card", []Fact{card(Right, 2)}, Met, 2},
		{"can do it", []Fact{read(1), said(Right, 2)}, Practised, 2},
		{"a wrong exercise", []Fact{x("a", Wrong, Direct, 1)}, Met, 1},
		{"an exercise right in part", []Fact{x("a", InPart, Near, 1)}, Practised, 1},
		{"an exercise with the hint", []Fact{x("a", WithHint, Near, 1)}, Practised, 1},
		{"too little weight", []Fact{x("a", Right, .2, 1), x("b", Right, .2, 2)}, Met, 1},
		{"little weights together", []Fact{x("a", Right, .2, 1), x("b", Right, .2, 2), x("c", Right, .2, 3)}, Practised, 3},
		{"two exercises on two days", known, Known, 1},
		{"two exercises on one evening", []Fact{x("a", Right, Direct, 0), x("b", Right, Direct, .1)}, Practised, 0},
		{"the first one again the next day", []Fact{x("a", Right, Direct, 0), x("b", Right, Direct, .1), x("a", Right, Direct, 1)}, Known, 1},
		{"the same exercise two times", []Fact{x("a", Right, Direct, 0), x("a", Right, Direct, 5)}, Practised, 0},
		{"two near exercises", []Fact{x("a", Right, Near, 0), x("b", Right, Near, 1)}, Practised, 0},
		{"three near exercises", []Fact{x("a", Right, Near, 0), x("b", Right, Near, 1), x("c", Right, Near, 2)}, Known, 2},
		{"one with the hint", []Fact{x("a", Right, Direct, 0), x("b", WithHint, Direct, 1)}, Practised, 0},
		{"what a person says makes nothing known", []Fact{said(Right, 0), x("a", Right, Direct, 1)}, Practised, 0},
		{"wrong after known", with(x("c", Wrong, Direct, 4)), Practised, 4},
		{"right after the wrong one", with(x("c", Wrong, Direct, 4), x("c", Right, Direct, 5)), Known, 5},
		{"right in part after the wrong one", with(x("c", Wrong, Direct, 4), x("c", InPart, Direct, 5)), Practised, 4},
		{"a wrong card lowers nothing", with(card(Wrong, 9)), Known, 1},
		{"after 20 days", with(x("a", Right, Direct, 21)), Known, 1},
		{"after 21 days", with(x("a", Right, Direct, 22)), Solid, 22},
		{"a card after 21 days", with(card(Right, 30)), Solid, 30},
		{"a card that was hard", with(card(InPart, 30)), Known, 1},
		{"a near exercise after 21 days", with(x("d", Right, Near, 22)), Solid, 22},
		{"wrong after solid", with(card(Right, 30), x("c", Wrong, Near, 31)), Practised, 31},
		{"solid needs 21 new days", with(card(Right, 30), x("c", Wrong, Near, 31), x("c", Right, Near, 32), card(Right, 40)), Known, 32},
		{"a proof that others found right", []Fact{x("a", InPart, Direct, 0), peer("a", Right, 0)}, Practised, 0},
		{"two of them", []Fact{peer("a", Right, 0), peer("b", Right, 1)}, Known, 1},
		{"a verdict on the same exercise", []Fact{x("a", Right, Direct, 0), peer("a", Right, 1)}, Practised, 0},
		{"a proof with a gap", []Fact{x("a", Right, Direct, 0), peer("b", WithGap, 1)}, Practised, 0},
		{"a check of the proof of another person", []Fact{peer("a", InPart, 2)}, Practised, 2},
		{"a check after known", with(peer("c", InPart, 4)), Known, 1},
		{"time alone", []Fact{x("a", Right, Direct, 0), x("b", Right, Direct, 900)}, Known, 900},
	} {
		for range 5 {
			rand.Shuffle(len(c.facts), func(i, j int) { c.facts[i], c.facts[j] = c.facts[j], c.facts[i] })
			state, since := Judge(c.facts)
			if state != c.want || state != Fresh && !since.Equal(day(c.since)) {
				t.Errorf("%s: got %s since %s, want %s since %s", c.name, state, since, c.want, day(c.since))
				break
			}
		}
	}
}

func TestStateAsText(t *testing.T) {
	for s := Fresh; s <= Solid; s++ {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var back State
		if err := json.Unmarshal(b, &back); err != nil || back != s {
			t.Errorf("%s: got %v, %v", b, back, err)
		}
	}
	var s State
	if err := json.Unmarshal([]byte(`"expert"`), &s); err == nil {
		t.Error("a state that does not exist has no error")
	}
}

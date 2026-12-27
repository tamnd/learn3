package post

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// votes writes the voters and the votes of a poll as "3: 1 2".
func votes(p Post) string {
	if p.Poll == nil {
		return "none"
	}
	out := fmt.Sprintf("%d:", p.Poll.Voters)
	for _, c := range p.Poll.Choices {
		out += fmt.Sprintf(" %d", c.Votes)
	}
	return out
}

func TestPoll(t *testing.T) {
	each(t, func(w *world) {
		first := w.add(kim, Draft{Text: "first"})
		for _, n := range []Draft{
			{Text: "x", Poll: &Ask{nil, 1}},
			{Text: "x", Poll: &Ask{[]string{"a"}, 1}},
			{Text: "x", Poll: &Ask{[]string{"a", "b", "c", "d", "e", "f"}, 1}},
			{Text: "x", Poll: &Ask{[]string{"a", " "}, 1}},
			{Text: "x", Poll: &Ask{[]string{"a b", " A  b "}, 1}},
			{Text: "x", Poll: &Ask{[]string{"a", strings.Repeat("ă", MaxChoice+1)}, 1}},
			{Text: "x", Poll: &Ask{[]string{"a", "b"}, 0}},
			{Text: "x", Poll: &Ask{[]string{"a", "b"}, MaxDays + 1}},
			{Text: "x", Quote: first.ID, Poll: &Ask{[]string{"a", "b"}, 1}},
			{Text: " ", Poll: &Ask{[]string{"a", "b"}, 1}},
		} {
			_, err := w.Create(w.ctx, w.as(kim), n)
			w.kind(errs.Invalid, err)
		}

		w.follows[lan], w.follows[minh] = []id.ID{kim}, []id.ID{kim}
		p := w.add(kim, Draft{Text: "Which one?", Audience: Followers, Poll: &Ask{[]string{" the\n *first*", "$x$ @lan"}, 3}})
		if c := p.Poll.Choices; len(c) != 2 || c[0].Text != "the *first*" || c[0].HTML != "the <em>first</em>" || strings.Contains(c[1].HTML, "<a") {
			t.Fatalf("the choices are %+v", c)
		}
		if !p.Poll.Results || !p.Poll.Ends.Equal(w.now.AddDate(0, 0, 3)) {
			t.Fatalf("the author sees %+v", p.Poll)
		}

		vote := func(v id.ID, n int) error {
			_, err := w.Vote(w.ctx, w.as(v), p.ID, n)
			return err
		}
		w.kind(errs.SignIn, vote(0, 1))
		w.kind(errs.Denied, vote(kim, 1))
		w.kind(errs.NotFound, vote(thu, 1)) // Thu does not follow Kim
		w.kind(errs.Invalid, vote(lan, 0))
		w.kind(errs.Invalid, vote(lan, 3))
		_, err := w.Vote(w.ctx, w.as(lan), first.ID, 1)
		w.kind(errs.NotFound, err)

		// A person sees the votes after an own vote.
		look := func(v id.ID) Post {
			got, err := w.Get(w.ctx, w.as(v), p.ID)
			w.ok(err)
			return got
		}
		w.ok(vote(lan, 2))
		w.kind(errs.Conflict, vote(lan, 1))
		w.same(votes(look(lan)), "1: 0 1")
		w.same(votes(look(kim)), "1: 0 1")
		w.same(votes(look(minh)), "1: 0 0")
		if a, b := look(lan).Poll, look(minh).Poll; a.Voted != 2 || !a.Results || b.Voted != 0 || b.Results {
			t.Fatalf("Lan sees %+v, and Minh sees %+v", a, b)
		}

		// A new text does not change the poll, but the question cannot go away.
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: " ", Version: 1})
		w.kind(errs.Invalid, err)
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "Which one of these?", Version: 1})
		w.ok(err)
		w.same(votes(look(lan)), "1: 0 1")
		q := w.add(kim, Draft{Text: "Vote here", Quote: p.ID})
		if !q.Quote.Poll {
			t.Fatal("the quote does not say that there is a poll")
		}

		w.now = p.Poll.Ends.Add(-time.Second)
		if look(minh).Poll.Ended {
			t.Fatal("the poll ended too early")
		}
		w.now = p.Poll.Ends
		w.same(votes(look(minh)), "1: 0 1")
		w.kind(errs.Conflict, vote(minh, 1))
		w.same(votes(look(minh)), "1: 0 1")
	})
}

// A person who sends two votes at the same time has one.
func TestVotesAtTheSameTime(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Text: "Which one?", Poll: &Ask{[]string{"a", "b"}, 1}})
		var g sync.WaitGroup
		done := make([]error, 12)
		for i := range done {
			g.Go(func() { _, done[i] = w.Vote(w.ctx, w.as([]id.ID{lan, minh, thu}[i%3]), p.ID, 1+i%2) })
		}
		g.Wait()
		good := 0
		for _, err := range done {
			if err == nil {
				good++
			} else if e, ok := errors.AsType[*errs.Error](err); !ok || e.Kind != errs.Conflict {
				t.Fatal(err)
			}
		}
		got, err := w.Get(w.ctx, w.as(kim), p.ID)
		w.ok(err)
		if c := got.Poll.Choices; good != 3 || got.Poll.Voters != 3 || c[0].Votes+c[1].Votes != 3 {
			t.Fatalf("%d votes were good, and the poll is %+v", good, got.Poll)
		}
	})
}

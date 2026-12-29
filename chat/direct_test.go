package chat

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// private makes the space talk a conversation of Kim and Lan. Minh cannot see it any more.
func (w *world) private() {
	people := []access.Person{{ID: kim, Handle: "kim"}, {ID: lan, Handle: "lan"}}
	delete(w.places, [2]id.ID{talk, minh})
	for _, x := range people {
		w.places[[2]id.ID{talk, x.ID}] = Place{ID: talk, Name: "Talk", Audience: access.In(talk), Rights: Rights{Read: true, Write: true}, Since: w.opt.IDs.Next(), People: people}
	}
}

// TestDirect writes in a conversation, which has one topic and a program that hears of each message.
func TestDirect(t *testing.T) {
	each(t, func(w *world) {
		w.private()
		var heard []string
		var fail error
		w.opt.Sent = func(_ *db.Tx, space, author, message id.ID) error {
			if fail == nil {
				heard = append(heard, fmt.Sprintf("%d %d %t", space, author, message != 0))
			}
			return fail
		}
		var last []id.ID
		w.opt.Deleted = func(_ *db.Tx, space, x id.ID) error {
			if space != talk {
				t.Errorf("the space is %v", space)
			}
			last = append(last, x)
			return nil
		}
		a := w.send(kim, Draft{Text: "Hello"})
		w.now = w.now.Add(48 * time.Hour)
		b := w.send(lan, Draft{Text: "Hi [a link](https://example.org) **there**", Reply: a.ID})
		c := w.send(kim, Draft{Topic: a.Topic, Text: "More"})
		if a.Topic != b.Topic || c.Topic != a.Topic {
			t.Errorf("the conversation has the topics %v, %v and %v", a.Topic, b.Topic, c.Topic)
		}
		if got := strings.Join(heard, ", "); got != "200 1 true, 200 2 true, 200 1 true" {
			t.Errorf("the program heard %s", got)
		}
		fail = errs.New(errs.Conflict, "wait")
		w.fails(errs.Conflict, kim, Draft{Text: "One too many"})
		fail = nil
		w.fails(errs.Invalid, kim, Draft{Name: "Rank", Text: "x"})
		w.fails(errs.Invalid, kim, Draft{About: exercise, Text: "x"})
		w.fails(errs.NotFound, minh, Draft{Text: "x"})
		w.reads(kim, a.Topic, "kim: Hello, lan: Hi [a link](https://example.org) **there**, kim: More")
		w.unread(kim, 1)
		w.unread(lan, 2)

		_, err := w.Move(w.ctx, as(kim), a.ID, Move{Name: "Rank"})
		w.kind(errs.Invalid, err)
		_, err = w.Settle(w.ctx, as(kim), a.Topic, true)
		w.kind(errs.Invalid, err)

		cards, err := w.Resolve(w.ctx, as(kim), []ref.Ref{ref.Of(ref.Topic, a.Topic), ref.Of(ref.Message, b.ID)})
		w.ok(err)
		if got := cards[ref.Of(ref.Topic, a.Topic)].Title; got != "Talk" || len(cards) != 2 {
			t.Errorf("the cards are %+v", cards)
		}
		few, err := w.Shorts(w.ctx, as(kim), 10, b.ID, 999)
		w.ok(err)
		if len(few) != 1 || few[b.ID].Text != "Hi a link…" {
			t.Errorf("the beginnings are %+v", few)
		}

		// The program always knows the newest message that is there.
		w.ok(w.Delete(w.ctx, as(kim), c.ID))
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.ok(w.Delete(w.ctx, as(kim), a.ID))
		if len(last) != 3 || last[0] != b.ID || last[1] != a.ID || last[2] != 0 {
			t.Errorf("the newest messages are %v, want %v, %v and 0", last, b.ID, a.ID)
		}
		if d := w.send(kim, Draft{Text: "Anybody?"}); d.Topic != a.Topic {
			t.Error("the conversation has a second topic")
		}

		// The space beside it is a channel, and the program hears nothing of it.
		n := len(heard)
		m, err := w.Send(w.ctx, as(kim), other, Draft{Text: "Here"})
		w.ok(err)
		w.ok(w.Delete(w.ctx, as(kim), m.ID))
		if len(heard) != n || len(last) != 3 {
			t.Error("the program heard of a channel")
		}
	})
}

// TestDirectSignals checks that only the people of a conversation hear of it.
func TestDirectSignals(t *testing.T) {
	w := start(t, dbtest.SQLite(t, sets...))
	w.private()
	ready, got := make(chan bool), make(chan string, 10)
	go func() {
		_ = w.d.Hear(t.Context(), "live", func() { close(ready) }, func(text string) { got <- text })
	}()
	<-ready
	hears := func(kind string) {
		t.Helper()
		for _, p := range []id.ID{kim, lan} {
			select {
			case text := <-got:
				if !strings.Contains(text, fmt.Sprintf(`"kind":%q`, kind)) || !strings.Contains(text, fmt.Sprintf(`"person":"%v"`, p)) || strings.Contains(text, `"space"`) {
					t.Errorf("the signal is %s, want %s for %s", text, kind, handles[p])
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("there is no signal %s", kind)
			}
		}
	}
	var marks []Mark
	w.opt.Read = func(_ *db.Tx, _ id.ID, list []Mark) error {
		marks = append(marks, list...)
		return nil
	}
	m := w.send(kim, Draft{Text: "Hello"})
	hears(SignalKind)
	if _, err := w.Edit(w.ctx, as(kim), m.ID, Edit{Text: "Hello Lan", Version: 1}); err != nil {
		t.Error(err)
	}
	hears(ChangeKind)
	w.ok(w.Read(w.ctx, as(lan), m.Topic, math.MaxInt64))
	if len(marks) != 1 || marks[0] != (Mark{talk, m.Topic, m.ID}) {
		t.Errorf("the marks are %v", marks)
	}
}

// TestModerateDirect hides a message of a conversation. The open pages of both people hear of it.
func TestModerateDirect(t *testing.T) {
	each(t, func(w *world) {
		w.private()
		a := w.send(kim, Draft{Text: "Buy my watches"})
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))
		var p Place
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
			p, _, err = found(tx, ref.Of(ref.Message, a.ID))
			return err
		}))
		if !p.Direct() || len(p.People) != 2 || p.People[0].ID != kim || p.People[1].ID != lan {
			t.Errorf("the signal goes to %+v", p.People)
		}
		var last []id.ID
		w.opt.Deleted = func(_ *db.Tx, _, x id.ID) error {
			last = append(last, x)
			return nil
		}
		w.hold(a.ID, true)
		w.see(lan, a.ID, "", true)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Remove(tx, ref.Of(ref.Message, a.ID)) }))
		if len(last) != 1 || last[0] != 0 {
			t.Errorf("the program heard %v", last)
		}
	})
}

package chat

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// may gives a person the rights of a moderator, or only the ones of a member.
func (w *world) may(p id.ID, r Rights) {
	x := w.places[[2]id.ID{talk, p}]
	x.Rights = r
	w.places[[2]id.ID{talk, p}] = x
}

var staff = Rights{Read: true, History: true, Write: true, Start: true, Move: true, Resolve: true, Delete: true, Hooks: true}

func (w *world) edit(p id.ID, m Message, text string) Message {
	w.t.Helper()
	m, err := w.Edit(w.ctx, as(p), m.ID, Edit{Text: text, Version: m.Version})
	w.ok(err)
	return m
}

func (w *world) move(p id.ID, m Message, mv Move) Message {
	w.t.Helper()
	m, err := w.Move(w.ctx, as(p), m.ID, mv)
	w.ok(err)
	return m
}

func (w *world) stays(want errs.Kind, p id.ID, m Message, mv Move) {
	w.t.Helper()
	_, err := w.Move(w.ctx, as(p), m.ID, mv)
	w.kind(want, err)
}

func (w *world) first(p, topic, want id.ID) {
	w.t.Helper()
	if got, err := w.FirstUnread(w.ctx, as(p), topic); err != nil || got != want {
		w.t.Fatalf("the first unread message of %s is %v, %v, want %v", handles[p], got, err, want)
	}
}

func TestEdit(t *testing.T) {
	each(t, func(w *world) {
		var got []event.Event
		w.bus.On("test", []string{"message.edited"}, func(_ context.Context, e event.Event) error {
			got = append(got, e)
			return nil
		})
		a := w.send(kim, Draft{About: exercise, Text: "One"})
		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))
		b := w.edit(kim, a, " Two, @lan ")
		if b.Text != "Two, @lan" || b.Version != 2 || b.Edited.IsZero() || !strings.Contains(b.HTML, "Two") || b.ID != a.ID {
			t.Errorf("the message is %+v", b)
		}
		w.reads(lan, a.Topic, "kim: Two, @lan")
		w.unread(lan, 0)
		if c := w.edit(kim, b, "Two, @lan"); c.Version != 2 {
			t.Error("the same text makes a new version")
		}
		_, err := w.Edit(w.ctx, as(kim), a.ID, Edit{Text: "Three", Version: 1})
		w.kind(errs.Conflict, err)
		w.edit(kim, b, "Three")

		list, err := w.Versions(w.ctx, as(lan), a.ID)
		w.ok(err)
		var texts []string
		for i, x := range list {
			texts = append(texts, x.Text)
			if x.N != i+1 || x.HTML == "" || x.At.IsZero() || i > 0 && !x.At.After(list[i-1].At) {
				t.Errorf("the version is %+v", x)
			}
		}
		if !slices.Equal(texts, []string{"One", "Two, @lan", "Three"}) {
			t.Errorf("the versions are %q", texts)
		}
		w.ok(w.FinishVersions(w.ctx, doc.View{}, list))

		// The nonce still belongs to the message.
		c := w.send(kim, Draft{Name: "Rank", Text: "x", Nonce: "n"})
		w.edit(kim, c, "y")
		if d := w.send(kim, Draft{Name: "Rank", Text: "x", Nonce: "n"}); d.ID != c.ID || d.Text != "y" {
			t.Errorf("the second try gives %+v", d)
		}

		for _, x := range []struct {
			p    id.ID
			text string
			kind errs.Kind
		}{{lan, "x", errs.Denied}, {thu, "x", errs.NotFound}, {0, "x", errs.SignIn}, {kim, " ", errs.Invalid}, {kim, strings.Repeat("x", MaxText+1), errs.Invalid}} {
			_, err := w.Edit(w.ctx, as(x.p), a.ID, Edit{Text: x.text, Version: 3})
			w.kind(x.kind, err)
		}
		w.may(lan, staff)
		_, err = w.Edit(w.ctx, as(lan), a.ID, Edit{Text: "x", Version: 3})
		w.kind(errs.Denied, err)
		w.may(kim, Rights{Read: true, History: true})
		_, err = w.Edit(w.ctx, as(kim), a.ID, Edit{Text: "x", Version: 3})
		w.kind(errs.Denied, err)
		w.may(kim, all)
		w.stop = kim
		_, err = w.Edit(w.ctx, as(kim), a.ID, Edit{Text: "x", Version: 3})
		w.kind(errs.Denied, err)

		// A person who does not see the author sees no old text.
		w.hides[lan] = []id.ID{kim}
		_, err = w.Versions(w.ctx, as(lan), a.ID)
		w.kind(errs.NotFound, err)
		_, err = w.Versions(w.ctx, as(thu), a.ID)
		w.kind(errs.NotFound, err)

		w.ok(w.bus.Drain(w.ctx))
		if len(got) != 3 {
			t.Fatalf("there are %d events", len(got))
		}
		d, err := got[0].Decode[Details]()
		w.ok(err)
		if e := got[0]; e.Object != ref.Of(ref.Message, a.ID) || e.Actor != kim || e.Audience != access.In(100) || !slices.Contains(e.About, exercise) || d.Topic != a.Topic || !slices.Equal(d.Mentions, []id.ID{lan}) {
			t.Errorf("the event is %+v with %+v", e, d)
		}
	})
}

func TestDelete(t *testing.T) {
	each(t, func(w *world) {
		var got []event.Event
		w.bus.On("test", []string{"message.deleted"}, func(_ context.Context, e event.Event) error {
			got = append(got, e)
			return nil
		})
		a := w.edit(kim, w.say(kim, "Rank", "Draft"), "Question")
		b := w.send(lan, Draft{Topic: a.Topic, Reply: a.ID, Text: "Answer"})
		c := w.say(kim, "Rank", "Last")
		w.kind(errs.Denied, w.Delete(w.ctx, as(lan), a.ID))
		w.kind(errs.NotFound, w.Delete(w.ctx, as(thu), a.ID))
		w.kind(errs.SignIn, w.Delete(w.ctx, as(0), a.ID))

		w.ok(w.Delete(w.ctx, as(kim), c.ID))
		w.topics(lan, "Rank 2 1 lan: Answer")
		w.kind(errs.NotFound, w.Delete(w.ctx, as(kim), c.ID))

		// The place of an answered message stays as long as the answer.
		w.stop = kim // a person who cannot write can still take back their own words
		w.ok(w.Delete(w.ctx, as(kim), a.ID))
		w.reads(minh, a.Topic, "removed, lan: Answer")
		w.topics(minh, "Rank 1 1 lan: Answer")
		if m, err := w.Get(w.ctx, as(minh), b.ID); err != nil || m.Reply == nil || !m.Reply.Removed || m.Reply.Hidden || m.Reply.Text != "" {
			t.Errorf("the answer is %+v, %v", m, err)
		}
		_, err := w.Versions(w.ctx, as(minh), a.ID)
		w.kind(errs.NotFound, err)

		w.may(minh, Rights{Read: true, History: true, Delete: true})
		w.ok(w.Delete(w.ctx, as(minh), b.ID))
		w.topics(minh)
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT (SELECT COUNT(*) FROM chat_message) + (SELECT COUNT(*) FROM chat_version)")
			if n != 0 {
				t.Errorf("%d rows are left", n)
			}
			return err
		}))

		w.ok(w.bus.Drain(w.ctx))
		if len(got) != 3 || got[2].Actor != minh || got[2].Author != lan || got[2].Object != ref.Of(ref.Message, b.ID) {
			t.Errorf("the events are %+v", got)
		}
	})
}

func TestMove(t *testing.T) {
	each(t, func(w *world) {
		w.may(kim, staff)
		a := w.say(lan, "Rank", "1")
		b := w.say(kim, "Rank", "2")
		c := w.send(lan, Draft{Topic: a.Topic, Reply: b.ID, Text: "3"})
		d := w.say(minh, "Trace", "4")

		// One message, by its author and by a person with the right.
		w.stays(errs.Denied, lan, b, Move{Name: "Other"})
		w.stays(errs.Denied, lan, a, Move{Name: "Other", What: Later})
		w.stays(errs.NotFound, thu, a, Move{Name: "Other"})
		w.stays(errs.SignIn, 0, a, Move{Name: "Other"})
		w.stays(errs.Invalid, kim, a, Move{})
		w.stays(errs.Invalid, kim, a, Move{Name: "Rank"})
		w.stays(errs.Invalid, kim, a, Move{Name: "Rank", What: Later})
		w.stays(errs.Invalid, kim, a, Move{Name: "x", What: "some"})
		w.stays(errs.Invalid, kim, a, Move{Name: "x", Topic: d.Topic})
		w.stays(errs.NotFound, kim, a, Move{Topic: 12345})
		m := w.move(lan, a, Move{Topic: d.Topic})
		if m.Topic != d.Topic || m.ID != a.ID {
			t.Errorf("the message is %+v", m)
		}
		w.reads(minh, d.Topic, "lan: 1, minh: 4")
		w.reads(minh, a.Topic, "kim: 2, lan: 3")
		w.topics(kim, "Trace 2 2 minh: 4", "Rank 2 1 lan: 3")

		// An answer keeps its message, also in another topic.
		m = w.move(lan, c, Move{Name: "New"})
		if m.Reply == nil || m.Reply.Topic != a.Topic || m.Reply.Text != "2" {
			t.Errorf("the reply is %+v", m.Reply)
		}
		x, err := w.Topic(w.ctx, as(lan), m.Topic)
		w.ok(err)
		if !x.Mine || x.Name != "New" {
			t.Errorf("the topic is %+v", x)
		}
		w.may(lan, Rights{Read: true, History: true, Write: true})
		w.stays(errs.Denied, lan, a, Move{Name: "One more"}) // this person cannot start a topic
		w.stop = kim
		w.stays(errs.Denied, kim, b, Move{Topic: d.Topic})
		w.stop = 0

		// A message and all later ones.
		e := w.say(kim, "Long", "5")
		f := w.say(minh, "Long", "6")
		w.say(lan, "Long", "7")
		if m = w.move(kim, f, Move{About: exercise, What: Later}); m.Topic == e.Topic {
			t.Error("the messages did not move")
		}
		w.reads(kim, e.Topic, "kim: 5")
		w.reads(kim, m.Topic, "minh: 6, lan: 7")

		// The last message leaves, and the address of the topic leads to the new one.
		w.move(kim, e, Move{Name: "trace"})
		w.reads(lan, e.Topic, "lan: 1, minh: 4, kim: 5")
		if x, err = w.Topic(w.ctx, as(lan), e.Topic); err != nil || x.ID != d.Topic {
			t.Errorf("the old address gives %+v, %v", x, err)
		}
		if m := w.send(lan, Draft{Topic: e.Topic, Text: "8"}); m.Topic != d.Topic {
			t.Errorf("a message for the old topic is in %v", m.Topic)
		}
		if m := w.say(lan, "Long", "9"); m.ID == 0 || m.Topic != e.Topic {
			t.Errorf("the name starts again as %v", m.Topic)
		}
		w.reads(lan, e.Topic, "lan: 9")
	})
}

// TestRename moves whole topics.
func TestRename(t *testing.T) {
	each(t, func(w *world) {
		w.may(kim, staff)
		a := w.say(lan, "Rnak", "1")
		w.say(minh, "Rnak", "2")
		m := w.move(kim, a, Move{Name: "Rank", What: Whole})
		if m.Topic != a.Topic {
			t.Error("a new name gives the topic another address")
		}
		w.topics(minh, "Rank 2 1 minh: 2")
		w.move(kim, a, Move{Name: "RANK", What: Whole})
		w.move(kim, a, Move{Name: "RANK", What: Whole}) // no change
		w.topics(minh, "RANK 2 1 minh: 2")
		if m := w.say(lan, "Rnak", "3"); m.Topic == a.Topic {
			t.Error("the old name still leads to the topic")
		}

		// The topic of a day gets a name, and the day gets a new topic with the next message.
		d := w.send(lan, Draft{Text: "4"})
		w.move(kim, d, Move{Name: "Today", What: Whole})
		if m := w.send(lan, Draft{Text: "5"}); m.Topic == d.Topic {
			t.Error("the day still has the topic with the name")
		}

		// A name that another topic has puts both together.
		b := w.say(kim, "Matrix rank", "6")
		m = w.move(kim, b, Move{Name: "rank", What: Whole})
		if m.Topic != a.Topic {
			t.Errorf("the message is in %v", m.Topic)
		}
		w.reads(lan, b.Topic, "lan: 1, minh: 2, kim: 6")

		// The name of a topic without messages is free, and its address leads to the topic with the name.
		c := w.say(lan, "Trace", "7")
		m = w.move(kim, c, Move{Name: "Matrix rank", What: Whole})
		if m.Topic != c.Topic {
			t.Error("the topic did not keep its address")
		}
		w.reads(lan, b.Topic, "lan: 7")

		// A person who does not see the beginning moves what they see.
		w.in(thu, Rights{Read: true, Write: true, Start: true, Move: true})
		e := w.say(minh, "RANK", "8")
		m = w.move(thu, e, Move{Name: "Later", What: Whole})
		w.reads(lan, m.Topic, "minh: 8")
		w.reads(lan, a.Topic, "lan: 1, minh: 2, kim: 6")
	})
}

// TestMoveUnread checks that a move loses no unread message.
func TestMoveUnread(t *testing.T) {
	each(t, func(w *world) {
		w.may(kim, staff)
		w.in(minh, all)
		old := w.say(kim, "To", "before thu")
		w.in(thu, all)
		a := w.say(kim, "From", "1")
		b := w.say(kim, "From", "2")
		c := w.say(kim, "To", "3")
		d := w.say(kim, "From", "4")

		w.ok(w.Read(w.ctx, as(lan), a.Topic, a.ID))       // lan read 1
		w.ok(w.Read(w.ctx, as(lan), c.Topic, c.ID))       // and 3
		w.ok(w.Read(w.ctx, as(minh), c.Topic, c.ID))      // minh read 3, and never opened the other topic
		w.ok(w.Read(w.ctx, as(thu), a.Topic, d.ID))       // thu read the other topic, and not this one
		w.move(kim, b, Move{Topic: c.Topic, What: Later}) // 2 and 4 go to "To"

		w.first(lan, c.Topic, b.ID)
		w.first(minh, c.Topic, b.ID)
		w.first(thu, c.Topic, b.ID)
		w.first(lan, a.Topic, 0)
		w.first(minh, a.Topic, a.ID)
		w.first(thu, a.Topic, 0)
		w.unread(thu, 3) // and not the message from before thu came
		w.unread(kim, 0)
		w.ok(w.Read(w.ctx, as(thu), c.Topic, d.ID))
		w.unread(thu, 0)

		// Nothing is unread, so nothing becomes unread.
		w.ok(w.ReadAll(w.ctx, as(lan), talk))
		w.move(kim, old, Move{Name: "New", What: Whole})
		w.move(kim, a, Move{Topic: c.Topic})
		w.unread(lan, 0)
	})
}

func TestMoveMany(t *testing.T) {
	each(t, func(w *world) {
		w.may(kim, staff)
		w.say(kim, "To", "x")
		a := w.say(kim, "From", "x")
		var b Message
		for range MaxMoved {
			b = w.say(kim, "From", "x")
		}
		w.stays(errs.Invalid, kim, a, Move{Name: "To", What: Whole})
		w.move(kim, a, Move{Name: "Other", What: Whole})
		w.move(kim, a, Move{Name: "To"})
		w.move(kim, b, Move{Name: "To", What: Whole})
		w.topics(kim, "To 1002 0 kim: x")
	})
}

func TestSettle(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(kim, "Rank", "1")
		settle := func(p id.ID, done bool) Topic {
			t.Helper()
			x, err := w.Settle(w.ctx, as(p), a.Topic, done)
			w.ok(err)
			if x.Resolved.IsZero() == done {
				t.Errorf("the topic is %+v", x)
			}
			return x
		}
		x := settle(kim, true)
		if y := settle(kim, true); !y.Resolved.Equal(x.Resolved) || !y.Mine {
			t.Errorf("the topic is %+v, and was %+v", y, x)
		}
		_, err := w.Settle(w.ctx, as(lan), a.Topic, false)
		w.kind(errs.Denied, err)
		w.say(lan, "Rank", "2")
		if x, err := w.Topic(w.ctx, as(lan), a.Topic); err != nil || x.Resolved.IsZero() || x.Mine {
			t.Errorf("the topic is %+v, %v", x, err)
		}
		w.may(lan, staff)
		settle(lan, false)
		w.may(kim, Rights{Read: true, History: true})
		_, err = w.Settle(w.ctx, as(kim), a.Topic, true)
		w.kind(errs.Denied, err)
		_, err = w.Settle(w.ctx, as(thu), a.Topic, true)
		w.kind(errs.NotFound, err)
		_, err = w.Settle(w.ctx, as(0), a.Topic, true)
		w.kind(errs.SignIn, err)
		d := w.send(lan, Draft{Text: "3"})
		_, err = w.Settle(w.ctx, as(lan), d.Topic, true)
		w.kind(errs.Invalid, err)
	})
}

// TestTendClear checks that the old texts go away with their messages, and that the author gets them in the export.
func TestTendClear(t *testing.T) {
	each(t, func(w *world) {
		a := w.edit(kim, w.say(kim, "Rank", "Before"), "After")
		w.edit(lan, w.say(lan, "Rank", "Mine before"), "Mine after")
		w.send(lan, Draft{Topic: a.Topic, Reply: a.ID, Text: "Yes"})

		var buf bytes.Buffer
		z := archive.New(&buf)
		w.ok(w.Export(w.ctx, kim, z.Folder("chat")))
		w.ok(z.Close("Test"))
		if text := unzip(t, buf.Bytes(), "chat/messages.json"); !strings.Contains(text, "Before") || strings.Contains(text, "Mine") {
			t.Errorf("the export is %s", text)
		}
		left := func(want int) {
			t.Helper()
			w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
				n, err := tx.One[int]("SELECT COUNT(*) FROM chat_version")
				if n != want {
					t.Errorf("there are %d old texts, want %d", n, want)
				}
				return err
			}))
		}
		left(2)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		left(1)
		w.shift(access.Audience{})
		w.ok(w.bus.Drain(w.ctx))
		left(0)
	})
}

func TestOnly(t *testing.T) {
	each(t, func(w *world) {
		a := w.say(kim, "Rank", "1")
		w.say(kim, "Rank", "2")
		for x, want := range map[id.ID]string{a.ID: "kim: 1", math.MaxInt64: ""} {
			l, err := w.Messages(w.ctx, as(lan), a.Topic, Range{Only: x})
			w.ok(err)
			if got := lines(l.Messages); got != want || l.Older != 0 || l.Newer != 0 || l.Place.ID != talk {
				t.Errorf("the message is %q with %+v", got, l)
			}
		}
	})
}

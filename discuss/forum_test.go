package discuss

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const channel, other id.ID = 200, 201

// The rights of a member, and of a person who looks after the channel.
var (
	member = ForumRights{Read: true, History: true, Write: true, Start: true}
	staff  = ForumRights{Read: true, History: true, Write: true, Start: true, Delete: true, Close: true}
)

// in gives a person rights in the two channels. Without a right, the person is not in the group.
func (w *world) in(person id.ID, r ForumRights) {
	if w.forums == nil {
		w.forums = map[[2]id.ID]Forum{}
	}
	for _, c := range []id.ID{channel, other} {
		w.forums[[2]id.ID{c, person}] = Forum{ID: c, Name: "Questions", Audience: access.In(100), Rights: r}
	}
}

func TestForum(t *testing.T) {
	each(t, func(w *world) {
		ctx, forum := w.t.Context(), Query{Channel: channel}
		w.in(kim, member)
		w.in(lan, member)
		open := w.ask(kim, "Public", exercise)
		one := w.start(kim, Draft{Title: "One", Text: "Why? #rank", Tried: "Rows.", About: exercise, Channel: channel})
		two := w.start(lan, Draft{Title: "Two", Text: "Hello.", Tried: "Nothing.", Kind: Discussion, Channel: channel})
		w.start(lan, Draft{Title: "Three", Channel: other})
		if one.Channel != channel || one.Kind != Question || one.May == nil || !one.May.Answer || one.May.Delete || open.May != nil {
			t.Errorf("the thread is %+v with %+v", one, one.May)
		}
		if two.Kind != Discussion || two.Tried != "" {
			t.Errorf("the discussion is %+v", two)
		}

		// The threads of a channel are in the list of the channel, and in no other one.
		w.is(w.lists(kim, forum), "Two One")
		w.is(w.lists(kim, Query{Channel: channel, Open: true}), "One")
		w.is(w.lists(kim, Query{Channel: channel, By: lan}), "Two")
		w.is(w.lists(kim, Query{Channel: channel, About: []ref.Ref{exercise}}), "One")
		w.is(w.lists(kim, Query{Channel: other}), "Three")
		for _, q := range []Query{{}, {By: kim}, {Open: true}, {All: true}, {About: []ref.Ref{exercise}}} {
			w.is(w.lists(kim, q), "Public")
		}
		some, err := w.Some(ctx, as(kim), []id.ID{open.ID, one.ID})
		w.ok(err)
		w.is(titles(some), "Public")
		named, err := w.Named(ctx, as(kim), []ref.Ref{exercise}, 5)
		w.ok(err)
		w.is(titles(named), "Public")

		// A question has a marked answer, and a discussion has the order of time.
		a := w.say(lan, one.ID, 0, "Look.", Hint)
		w.say(kim, one.ID, a.ID, "Thanks.", "")
		b := w.say(kim, two.ID, 0, "First.", "")
		c := w.say(lan, two.ID, 0, "Second.", "")
		w.helped[ref.Of(ref.Comment, c.ID)] = 3
		w.is(w.sees(kim, two.ID), "First. Second.")
		w.ok(w.Mark(ctx, as(kim), one.ID, a.ID))
		w.fails(errs.NotFound, w.Mark(ctx, as(lan), two.ID, b.ID))
		w.is(w.lists(kim, Query{Channel: channel, Open: true}), "")

		// Nobody else can find anything there, also not with the address of a text.
		for _, x := range []access.Viewer{as(minh), {}} {
			_, err := w.List(ctx, x, forum)
			w.fails(errs.NotFound, err)
			_, err = w.Talk(ctx, x, one.ID, 1)
			w.fails(errs.NotFound, err)
			_, err = w.Comment(ctx, x, a.ID)
			w.fails(errs.NotFound, err)
			_, _, err = w.Locate(ctx, x, a.ID)
			w.fails(errs.NotFound, err)
			_, err = w.Versions(ctx, x, one.ID)
			w.fails(errs.NotFound, err)
			cards, err := w.Resolve(ctx, x, []ref.Ref{ref.Of(ref.Thread, one.ID), ref.Of(ref.Comment, a.ID), ref.Of(ref.Thread, open.ID)})
			w.ok(err)
			if len(cards) != 1 {
				t.Errorf("a person who is not in the group sees the cards %v", cards)
			}
		}
		_, err = w.Say(ctx, as(minh), one.ID, Say{Text: "Hello"})
		w.fails(errs.NotFound, err)
		_, err = w.Ask(ctx, as(minh), Draft{Title: "Hello", Channel: channel})
		w.fails(errs.NotFound, err)
		cards, err := w.Resolve(ctx, as(lan), []ref.Ref{ref.Of(ref.Thread, two.ID), ref.Of(ref.Comment, a.ID)})
		w.ok(err)
		if len(cards) != 2 || cards[ref.Of(ref.Comment, a.ID)].Title != "One" {
			t.Errorf("a member sees the cards %v", cards)
		}

		// Only a channel has discussions.
		_, err = w.Ask(ctx, as(kim), Draft{Title: "Hello", Kind: Discussion})
		w.fails(errs.Invalid, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: "Hello", Kind: Proof, Channel: channel})
		w.fails(errs.Invalid, err)
	})
}

// The channel alone says what a person can do, also with the texts that the person wrote.
func TestForumRights(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.in(kim, member)
		w.in(lan, member)
		w.in(minh, staff)
		one := w.start(kim, Draft{Title: "One", Channel: channel})
		a := w.say(lan, one.ID, 0, "Look.", "")
		words := "Other words."

		// A person who can only read.
		w.in(lan, ForumRights{Read: true, History: true, Write: true})
		_, err := w.Ask(ctx, as(lan), Draft{Title: "Hello", Channel: channel})
		w.fails(errs.Denied, err)
		w.say(lan, one.ID, 0, "Again.", "")
		w.in(lan, ForumRights{Read: true, History: true})
		_, err = w.Say(ctx, as(lan), one.ID, Say{Text: "Hello"})
		w.fails(errs.Denied, err)
		_, err = w.Edit(ctx, as(lan), a.ID, Edit{Text: words, Version: 1})
		w.fails(errs.Denied, err)
		w.in(kim, ForumRights{Read: true, History: true})
		_, err = w.Change(ctx, as(kim), one.ID, Change{Text: &words, Version: 1})
		w.fails(errs.Denied, err)

		// A person who left cannot open their own question. They can still take a text back.
		w.in(kim, ForumRights{})
		w.in(lan, ForumRights{})
		_, err = w.Get(ctx, as(kim), one.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Edit(ctx, as(lan), a.ID, Edit{Text: words, Version: 1})
		w.fails(errs.NotFound, err)
		w.ok(w.DeleteComment(ctx, as(lan), a.ID))
		w.is(w.sees(minh, one.ID), "Again.")

		// The people who look after the channel close a thread and delete texts, also of a person who blocked them.
		w.in(kim, member)
		w.in(lan, member)
		w.fails(errs.Denied, w.CloseThread(ctx, as(kim), one.ID, true))
		w.ok(w.CloseThread(ctx, as(minh), one.ID, true))
		_, err = w.Say(ctx, as(lan), one.ID, Say{Text: "Hello"})
		w.fails(errs.Denied, err)
		w.is(w.lists(kim, Query{Channel: channel, Open: true}), "")
		x, err := w.Get(ctx, as(lan), one.ID)
		w.ok(err)
		if !x.Closed || x.May.Answer || x.May.Close {
			t.Errorf("the closed thread is %+v with %+v", x, x.May)
		}
		w.ok(w.CloseThread(ctx, as(minh), one.ID, false))
		b := w.say(lan, one.ID, 0, "Bad words.", "")
		w.blocked[lan] = []id.ID{minh}
		w.blocked[kim] = []id.ID{minh}
		w.is(w.sees(minh, one.ID), "Again. Bad words.")
		w.fails(errs.Denied, w.DeleteComment(ctx, as(kim), b.ID))
		w.ok(w.DeleteComment(ctx, as(minh), b.ID))
		w.is(w.sees(kim, one.ID), "Again.")
		w.fails(errs.Denied, w.Delete(ctx, as(lan), one.ID))
		w.ok(w.Delete(ctx, as(minh), one.ID))
		w.is(w.lists(kim, Query{Channel: channel}), "")

		// The right is for the channel only.
		open := w.ask(kim, "Public", ref.Ref{})
		w.blocked[kim] = nil
		w.fails(errs.Denied, w.Delete(ctx, as(minh), open.ID))
		w.fails(errs.Denied, w.CloseThread(ctx, as(minh), open.ID, true))
	})
}

// A person without the right to see old texts sees the threads from the day when they joined.
func TestForumHistory(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.in(kim, member)
		old := w.start(kim, Draft{Title: "Old", Channel: channel})
		w.start(kim, Draft{Title: "New", Channel: channel})
		f := Forum{ID: channel, Audience: access.In(100), Rights: ForumRights{Read: true}}
		for since, want := range map[id.ID]string{0: "", old.ID: "New", 1: "New Old"} {
			f.Since = since
			w.forums[[2]id.ID{channel, lan}] = f
			w.is(w.lists(lan, Query{Channel: channel}), want)
			_, err := w.Get(ctx, as(lan), old.ID)
			if (err == nil) != strings.Contains(want, "Old") {
				t.Errorf("a person who joined at %v opens the old thread: %v", since, err)
			}
			cards, err := w.Resolve(ctx, as(lan), []ref.Ref{ref.Of(ref.Thread, old.ID)})
			w.ok(err)
			if (len(cards) == 1) != strings.Contains(want, "Old") {
				t.Errorf("a person who joined at %v sees the cards %v", since, cards)
			}
		}
	})
}

// The limits for new accounts are for the texts that everybody can read.
func TestForumNewcomers(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.new = Newcomers{Days: 1, Stayed: 1, Questions: 1, Answers: 1}
		w.in(kim, member)
		one := w.start(kim, Draft{Title: "One", Channel: channel})
		w.start(kim, Draft{Title: "Two", Channel: channel})
		w.say(kim, one.ID, 0, "First.", "")
		w.say(kim, one.ID, 0, "Second.", "")
		w.now = w.now.AddDate(0, 0, 5) // the texts in the channel stayed up, and they do not count
		open := w.ask(kim, "Public", ref.Ref{})
		w.say(kim, open.ID, 0, "Third.", "")
		_, err := w.Ask(ctx, as(kim), Draft{Title: "More"})
		w.fails(errs.TooMany, err)
		_, err = w.Say(ctx, as(kim), open.ID, Say{Text: "More"})
		w.fails(errs.TooMany, err)
	})
}

func TestForumShift(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		b := event.NewBus(w.d, nil)
		w.Subscribe(b)
		var heard []string
		b.On("test", []string{"thread.edited", "thread.deleted", "comment.edited", "comment.deleted"}, func(_ context.Context, e event.Event) error {
			heard = append(heard, fmt.Sprintf("%s %d %d %d", e.Kind, e.Level, e.Space, len(e.About)))
			return nil
		})
		shift := func(to access.Audience) string {
			t.Helper()
			heard = nil
			w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Shift(tx, channel, to) }))
			w.ok(b.Drain(ctx))
			slices.Sort(heard)
			return strings.Join(slices.Compact(slices.Clone(heard)), ", ")
		}
		w.is(shift(access.In(channel)), "") // nothing is there

		w.in(kim, member)
		w.in(lan, member)
		one := w.start(kim, Draft{Title: "One", Text: "A #rank", Channel: channel})
		two := w.start(kim, Draft{Title: "Two", Channel: channel})
		keep := w.start(kim, Draft{Title: "Three", Channel: other})
		words := "Changed. #rank"
		_, err := w.Change(ctx, as(kim), one.ID, Change{Text: &words, Version: 1})
		w.ok(err)
		a := w.say(lan, one.ID, 0, "Look at #rank", "")
		w.say(kim, one.ID, a.ID, "Thanks.", "")
		w.say(lan, two.ID, 0, "Stays.", "")
		w.ok(w.Delete(ctx, as(kim), two.ID))
		for i := range shiftStep { // more than one step
			w.say(lan, keep.ID, 0, fmt.Sprint("Other ", i), "")
			w.say(lan, one.ID, 0, fmt.Sprint("More ", i), "")
		}
		w.ok(b.Drain(ctx))

		// The channel is closed: each text has an event with the new audience and with its tags.
		w.is(shift(access.In(channel)), "comment.edited 1 200 0, comment.edited 1 200 1, thread.edited 1 200 1")
		if n := len(heard); n != shiftStep+4 {
			t.Errorf("there are %d events", n)
		}
		texts, err := w.Texts(ctx, ref.Thread, 0, w.opt.IDs.Next(), 10)
		w.ok(err)
		if len(texts) != 2 || texts[0].Audience != access.In(channel) || texts[1].Audience != access.In(100) {
			t.Errorf("the texts are %+v", texts)
		}

		// The channel is deleted: nothing of it is left, and the other channel is as it was.
		w.is(shift(access.Audience{}), "comment.deleted 0 0 0, thread.deleted 0 0 0")
		if n := len(heard); n != shiftStep+4 {
			t.Errorf("there are %d events", n)
		}
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			for q, want := range map[string]int{"thread": 1, "comment": shiftStep, "version": 0} {
				if n, err := tx.One[int]("SELECT COUNT(*) FROM discuss_" + q); err != nil || n != want {
					t.Errorf("the table %s has %d rows: %v", q, n, err)
				}
			}
			return nil
		}))
		w.is(w.lists(kim, Query{Channel: other}), "Three")
	})
}

// The copy of the data of a person says where a thread was.
func TestForumExport(t *testing.T) {
	each(t, func(w *world) {
		w.in(kim, member)
		w.start(kim, Draft{Title: "One", Kind: Discussion, Channel: channel})
		out := w.export(kim)
		for _, want := range []string{`"channel"`, channel.String(), `"discussion"`} {
			if !strings.Contains(out, want) {
				t.Errorf("the copy has no %s", want)
			}
		}
	})
}

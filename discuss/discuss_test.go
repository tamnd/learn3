package discuss

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	thu
)

// crowd is a small set of people for the tests.
type crowd struct {
	names   map[string]id.ID
	gone    []id.ID
	muted   map[id.ID][]id.ID
	blocked map[id.ID][]id.ID
}

func (c *crowd) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for h, i := range c.names {
		if slices.Contains(ids, i) && !slices.Contains(c.gone, i) {
			out[i] = access.Person{ID: i, Handle: h, Name: strings.ToUpper(h[:1]) + h[1:]}
		}
	}
	return out, nil
}

func (c *crowd) Handles(_ context.Context, handles []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range handles {
		if i, ok := c.names[h]; ok {
			out[h] = i
		}
	}
	return out, nil
}

func (c *crowd) Hidden(_ context.Context, v id.ID) ([]id.ID, error) {
	list := slices.Concat(c.muted[v], c.blocked[v])
	for by, people := range c.blocked {
		if slices.Contains(people, v) {
			list = append(list, by)
		}
	}
	return list, nil
}

func (c *crowd) Blocks(_ context.Context, a, b id.ID) (bool, error) {
	return slices.Contains(c.blocked[a], b) || slices.Contains(c.blocked[b], a), nil
}

type world struct {
	*Service
	*crowd
	t      *testing.T
	d      *db.DB
	now    time.Time
	new    Newcomers // no limits, until a test sets them
	helped map[ref.Ref]int
	away   bool           // the article is not public any more
	quiet  map[id.ID]bool // the people who cannot write under the note
	book   map[ref.Ref]Passage
	work   map[id.ID]Attempt
	ties   map[ref.Ref][]ref.Ref // the concepts of the things
	knows  map[id.ID][]ref.Ref
	forums map[[2]id.ID]Forum // by channel and person
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC), helped: map[ref.Ref]int{}}
		w.crowd = &crowd{names: map[string]id.ID{"kim": kim, "lan": lan, "minh": minh, "thu": thu}, muted: map[id.ID][]id.ID{}, blocked: map[id.ID][]id.ID{}}
		s, err := New(d, Options{
			People: w.crowd,
			Cards: func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
				out, err := w.Resolve(ctx, access.From(ctx), refs)
				for _, r := range refs {
					if r.Kind == ref.Exercise || r.Kind == ref.Concept || r == section {
						out[r] = ref.Card{Ref: r, Title: "Rank", URL: "/library/" + r.Key}
					}
				}
				return out, err
			},
			Places:  w.places,
			Passage: func(_ context.Context, x ref.Ref, _ string) (Passage, error) { return w.book[x], nil },
			Attempt: func(_ context.Context, x id.ID) (Attempt, error) {
				a, ok := w.work[x]
				if !ok {
					return a, errGone
				}
				return a, nil
			},
			Concepts: func(_ context.Context, things []ref.Ref) (out []ref.Ref, err error) {
				for _, x := range things {
					out = append(out, w.ties[x]...)
				}
				return out, nil
			},
			Forums: func(_ context.Context, v access.Viewer, channel id.ID) (Forum, error) {
				return w.forums[[2]id.ID{channel, v.User}], nil
			},
			Known:     func(_ context.Context, v access.Viewer) ([]ref.Ref, error) { return w.knows[v.User], nil },
			Helped:    func(context.Context, []ref.Ref) (map[ref.Ref]int, error) { return w.helped, nil },
			Subject:   "math",
			Now:       func() time.Time { return w.now },
			Newcomers: &w.new,
			Pace:      &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		})
		if err != nil {
			t.Fatal(err)
		}
		w.Service = s
		fn(w)
	}, event.Migrations, db.Set{Feature: "discuss", FS: files})
}

func as(person id.ID) access.Viewer { return access.Viewer{User: person, Lang: "en"} }

var exercise = ref.Ref{Kind: ref.Exercise, Key: "math/exr:rank"}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) fails(kind errs.Kind, err error) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != kind {
		w.t.Fatalf("the error is %v, want the kind %v", err, kind)
	}
}

// ask asks a question, one minute after the last text.
func (w *world) ask(person id.ID, title string, about ref.Ref) Thread {
	w.t.Helper()
	return w.start(person, Draft{Title: title, Text: "Why?", About: about})
}

// start publishes a thread, one minute after the last text.
func (w *world) start(person id.ID, n Draft) Thread {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	t, err := w.Ask(w.t.Context(), as(person), n)
	w.ok(err)
	return t
}

// say answers a question, or a comment.
func (w *world) say(person, thread, to id.ID, text string, gives Gives) Comment {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	c, err := w.Say(w.t.Context(), as(person), thread, Say{Text: text, ReplyTo: to, Gives: gives})
	w.ok(err)
	return c
}

// sees returns the texts of a question as a person sees them, each answer with its replies.
func (w *world) sees(person, thread id.ID) string {
	w.t.Helper()
	talk, err := w.Talk(w.t.Context(), as(person), thread, 1)
	w.ok(err)
	return shown(talk)
}

// shown returns the texts of a page.
func shown(talk Talk) string {
	name := func(c Comment) string {
		switch {
		case c.Removed:
			return "removed"
		case c.Text == "":
			return "hidden"
		}
		return c.Text
	}
	var out []string
	for _, a := range talk.Answers {
		s := name(a.Comment)
		if len(a.Replies) > 0 {
			var replies []string
			for _, r := range a.Replies {
				replies = append(replies, name(r))
			}
			s += "(" + strings.Join(replies, " ") + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// lists returns the titles in a list.
func (w *world) lists(person id.ID, q Query) string {
	w.t.Helper()
	l, err := w.List(w.t.Context(), as(person), q)
	w.ok(err)
	return titles(l.Threads)
}

func titles(list []Thread) string {
	var out []string
	for _, t := range list {
		out = append(out, t.Title)
	}
	return strings.Join(out, " ")
}

func (w *world) is(got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Errorf("it is %q, want %q", got, want)
	}
}

func TestAsk(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q, err := w.Ask(ctx, as(kim), Draft{Title: " Why is\n$\\det(AB)$ a product? ", Text: "See @exr:rank.\n\n::: proof\nIt is **not** clear.\n:::", Tried: "I used $2\\times 2$.", About: exercise})
		w.ok(err)
		if q.Title != "Why is $\\det(AB)$ a product?" || q.Author.Handle != "kim" || q.Version != 1 || q.Lang != "en" || q.Active != q.ID || !strings.Contains(q.HTML, "<strong>not</strong>") || q.TriedHTML == "" {
			t.Errorf("the question is %+v", q)
		}
		w.ok(w.Finish(access.With(ctx, as(lan)), doc.View{}, []*Thread{&q}))
		if q.Card == nil || q.Card.Title != "Rank" || !strings.Contains(q.HTML, "/library/math/exr:rank") {
			t.Errorf("after Finish, the card is %+v and the text is %s", q.Card, q.HTML)
		}
		_, err = w.Ask(ctx, access.Viewer{}, Draft{Title: "Why?"})
		w.fails(errs.SignIn, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: " "})
		w.fails(errs.Invalid, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: strings.Repeat("a", MaxTitle+1)})
		w.fails(errs.Invalid, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: "Why?", Text: strings.Repeat("a", MaxText+1)})
		w.fails(errs.Invalid, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: "Why?", About: ref.Of(ref.Thread, 7)})
		w.fails(errs.Invalid, err)
		_, err = w.Ask(ctx, as(kim), Draft{Title: "Why?", Lang: "a long language"})
		w.fails(errs.Invalid, err)
	})
}

func TestChange(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "One", exercise)
		title, tried := "Two", "I drew it."
		w.now = w.now.Add(time.Hour)
		_, err := w.Change(ctx, as(lan), q.ID, Change{Title: &title, Version: 1})
		w.fails(errs.Denied, err)
		n, err := w.Change(ctx, as(kim), q.ID, Change{Title: &title, Tried: &tried, Version: 1})
		w.ok(err)
		if n.Title != "Two" || n.Text != "Why?" || n.Tried != tried || n.Version != 2 || !n.Edited.Equal(w.now) {
			t.Errorf("the question is %+v", n)
		}
		title = "Three"
		_, err = w.Change(ctx, as(kim), q.ID, Change{Title: &title, Version: 1})
		w.fails(errs.Conflict, err)
		title = "Two"
		n, err = w.Change(ctx, as(kim), q.ID, Change{Title: &title, Version: 1}) // no change
		w.ok(err)
		if n.Version != 2 {
			t.Errorf("a change of nothing made the version %d", n.Version)
		}
		list, err := w.Versions(ctx, as(lan), q.ID)
		w.ok(err)
		if len(list) != 2 || list[0].Title != "One" || list[0].Heading != "One" || list[0].Tried != "" || !list[0].At.Equal(q.At) || list[1].Title != "Two" || list[1].TriedHTML == "" {
			t.Errorf("the versions are %+v", list)
		}
	})
}

func TestAnswers(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", exercise)
		full := w.say(lan, q.ID, 0, "solution", Solution)
		one := w.say(lan, q.ID, 0, "one", "")
		two := w.say(minh, q.ID, 0, "two", "")
		w.say(minh, q.ID, 0, "hint", Hint)
		w.is(w.sees(thu, q.ID), "hint one two solution")
		w.helped[ref.Of(ref.Comment, two.ID)] = 3
		w.is(w.sees(thu, q.ID), "hint two one solution")

		// A reply to a reply is in the list of the same answer.
		r := w.say(kim, q.ID, one.ID, "r1", "")
		if r2 := w.say(lan, q.ID, r.ID, "r2", ""); r2.ReplyTo != one.ID {
			t.Errorf("the reply is under %s, want %s", r2.ReplyTo, one.ID)
		}
		w.is(w.sees(thu, q.ID), "hint two one(r1 r2) solution")

		w.fails(errs.Denied, w.Mark(ctx, as(lan), q.ID, one.ID))
		w.fails(errs.NotFound, w.Mark(ctx, as(kim), q.ID, r.ID))
		w.ok(w.Mark(ctx, as(kim), q.ID, full.ID))
		w.is(w.sees(thu, q.ID), "solution hint two one(r1 r2)")
		now, err := w.Get(ctx, as(thu), q.ID)
		w.ok(err)
		if now.Marked != full.ID || now.Answers != 4 {
			t.Errorf("the question is %+v", now)
		}
		other := w.ask(kim, "Other", ref.Ref{})
		w.fails(errs.NotFound, w.Mark(ctx, as(kim), other.ID, one.ID))
		w.is(w.lists(thu, Query{Open: true}), "Other")
		w.is(w.lists(thu, Query{}), "Other Q")
		w.is(w.lists(thu, Query{About: []ref.Ref{exercise}}), "Q")
		w.is(w.lists(thu, Query{By: lan}), "")

		// The mark goes away with its answer.
		w.ok(w.DeleteComment(ctx, as(lan), full.ID))
		w.is(w.lists(thu, Query{Open: true}), "Other Q")
		w.ok(w.Mark(ctx, as(kim), q.ID, one.ID))
		w.ok(w.Mark(ctx, as(kim), q.ID, 0))
		w.is(w.lists(thu, Query{Open: true}), "Other Q")

		_, err = w.Say(ctx, as(lan), other.ID, Say{Text: "x", Gives: Hint})
		w.fails(errs.Invalid, err)
		_, err = w.Say(ctx, as(lan), q.ID, Say{Text: "x", ReplyTo: one.ID, Gives: Hint})
		w.fails(errs.Invalid, err)
		_, err = w.Say(ctx, as(lan), q.ID, Say{Text: "x", Gives: "all"})
		w.fails(errs.Invalid, err)
		_, err = w.Say(ctx, as(lan), other.ID, Say{Text: "x", ReplyTo: one.ID})
		w.fails(errs.NotFound, err)
		_, err = w.Say(ctx, as(lan), q.ID, Say{Text: " "})
		w.fails(errs.Invalid, err)
		_, err = w.Say(ctx, as(lan), q.ID, Say{Text: strings.Repeat("a", MaxReply+1), ReplyTo: one.ID})
		w.fails(errs.Invalid, err)
		_, err = w.Say(ctx, access.Viewer{}, q.ID, Say{Text: "x"})
		w.fails(errs.SignIn, err)
		_, err = w.Say(ctx, as(lan), 99, Say{Text: "x"})
		w.fails(errs.NotFound, err)
	})
}

func TestEditAnswer(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", exercise)
		c := w.say(lan, q.ID, 0, "one", "")
		gives := Solution
		n, err := w.Edit(ctx, as(lan), c.ID, Edit{Text: "one", Gives: &gives, Version: 1})
		w.ok(err)
		if n.Gives != Solution || n.Version != 1 || !n.Edited.IsZero() {
			t.Errorf("after a change of what it gives, the answer is %+v", n)
		}
		n, err = w.Edit(ctx, as(lan), c.ID, Edit{Text: "two", Version: 1})
		w.ok(err)
		if n.Text != "two" || n.Gives != Solution || n.Version != 2 || n.Edited.IsZero() {
			t.Errorf("the answer is %+v", n)
		}
		_, err = w.Edit(ctx, as(lan), c.ID, Edit{Text: "three", Version: 1})
		w.fails(errs.Conflict, err)
		_, err = w.Edit(ctx, as(kim), c.ID, Edit{Text: "three", Version: 2})
		w.fails(errs.Denied, err)
		list, err := w.CommentVersions(ctx, as(kim), c.ID)
		w.ok(err)
		if len(list) != 2 || list[0].Text != "one" || list[1].Text != "two" {
			t.Errorf("the versions are %+v", list)
		}
	})
}

// A text goes away completely, or leaves a place when other people wrote below it. The last text takes the place with it.
func TestDelete(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		alone := w.ask(kim, "Alone", exercise)
		w.ok(w.Delete(ctx, as(kim), alone.ID))
		_, err := w.Get(ctx, as(kim), alone.ID)
		w.fails(errs.NotFound, err)

		q := w.ask(kim, "Q", exercise)
		one := w.say(lan, q.ID, 0, "one", "")
		r := w.say(minh, q.ID, one.ID, "r", "")
		two := w.say(minh, q.ID, 0, "two", "")
		w.fails(errs.Denied, w.Delete(ctx, as(lan), q.ID))
		w.fails(errs.Denied, w.DeleteComment(ctx, as(kim), one.ID))
		w.ok(w.DeleteComment(ctx, as(lan), one.ID))
		w.is(w.sees(thu, q.ID), "removed(r) two")
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x", ReplyTo: one.ID})
		w.fails(errs.NotFound, err)

		w.ok(w.Delete(ctx, as(kim), q.ID))
		now, err := w.Get(ctx, as(kim), q.ID)
		w.ok(err)
		if !now.Removed || now.Title != "" || now.Author.Handle != "" || now.About != exercise || now.Answers != 1 {
			t.Errorf("the deleted question is %+v", now)
		}
		w.is(w.lists(thu, Query{}), "")
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x"})
		w.fails(errs.Denied, err)

		w.ok(w.DeleteComment(ctx, as(minh), r.ID))
		w.is(w.sees(thu, q.ID), "two")
		w.ok(w.DeleteComment(ctx, as(minh), two.ID))
		_, err = w.Get(ctx, as(thu), q.ID)
		w.fails(errs.NotFound, err)
		w.empty()
	})
}

// empty checks that no row is left.
func (w *world) empty() {
	w.t.Helper()
	w.ok(w.d.Read(w.t.Context(), func(tx *db.Tx) error {
		for _, table := range []string{"discuss_thread", "discuss_comment", "discuss_version", "discuss_erratum", "discuss_proof", "discuss_check", "discuss_remark", "discuss_near"} {
			n, err := tx.One[int]("SELECT COUNT(*) FROM " + table)
			if err != nil {
				return err
			}
			if n != 0 {
				w.t.Errorf("%s has %d rows", table, n)
			}
		}
		return nil
	}))
}

func TestHidden(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", exercise)
		one := w.say(lan, q.ID, 0, "one", "")
		w.say(minh, q.ID, one.ID, "r", "")
		two := w.say(lan, q.ID, 0, "two", "")
		w.ok(w.Mark(ctx, as(kim), q.ID, one.ID))
		hide := func(kind ref.Kind, x id.ID, hide bool) {
			t.Helper()
			w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(kind, x), hide) }))
		}
		hide(ref.Comment, one.ID, true)
		hide(ref.Comment, two.ID, true)
		w.is(w.sees(thu, q.ID), "hidden(r)")
		w.is(w.sees(lan, q.ID), "one(r) two")
		now, err := w.Get(ctx, as(thu), q.ID)
		w.ok(err)
		if now.Marked != 0 || now.Answers != 0 {
			t.Errorf("the question counts a hidden answer: %+v", now)
		}
		_, err = w.Comment(ctx, as(thu), one.ID)
		w.fails(errs.NotFound, err)
		_, err = w.CommentVersions(ctx, as(thu), one.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x", ReplyTo: one.ID})
		w.fails(errs.Denied, err)
		w.fails(errs.NotFound, w.Mark(ctx, as(kim), q.ID, one.ID))
		hide(ref.Comment, one.ID, false)
		w.is(w.sees(thu, q.ID), "one(r)")

		hide(ref.Thread, q.ID, true)
		w.is(w.lists(thu, Query{}), "")
		w.is(w.lists(kim, Query{}), "Q")
		now, err = w.Get(ctx, as(thu), q.ID)
		w.ok(err)
		if !now.Hidden || now.Title != "" || now.Text != "" || now.Author.ID != 0 {
			t.Errorf("another person sees %+v", now)
		}
		_, err = w.Versions(ctx, as(thu), q.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x"})
		w.fails(errs.Denied, err)
		cards, err := w.Resolve(ctx, as(thu), []ref.Ref{ref.Of(ref.Thread, q.ID), ref.Of(ref.Comment, one.ID)})
		w.ok(err)
		if len(cards) != 0 {
			t.Errorf("the hidden question has the cards %+v", cards)
		}
		seen, c, err := w.Inspect(ctx, "en", ref.Of(ref.Comment, two.ID))
		w.ok(err)
		if seen.Title != "Q" || c == nil || c.Text != "two" {
			t.Errorf("a moderator sees %+v and %+v", seen, c)
		}
		card, text, err := w.Copy(ctx, ref.Of(ref.Comment, two.ID))
		w.ok(err)
		if card.Author != lan || card.Title != "Q" || text != "two" {
			t.Errorf("the copy is %+v %q", card, text)
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Remove(tx, ref.Of(ref.Thread, q.ID)) }))
		_, _, err = w.Copy(ctx, ref.Of(ref.Thread, q.ID))
		w.fails(errs.NotFound, err)
	})
}

func TestPeople(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", ref.Ref{})
		w.say(lan, q.ID, 0, "one", "")
		two := w.say(minh, q.ID, 0, "two", "")
		w.say(lan, q.ID, two.ID, "r", "")
		w.muted[thu] = []id.ID{lan}
		w.is(w.sees(thu, q.ID), "two")
		w.muted[thu] = nil
		w.blocked[kim] = []id.ID{thu}
		_, err := w.Get(ctx, as(thu), q.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x"})
		w.fails(errs.NotFound, err)
		w.is(w.lists(thu, Query{}), "")
		w.blocked[kim] = nil
		w.blocked[minh] = []id.ID{thu}
		w.is(w.sees(thu, q.ID), "one")
		_, err = w.Say(ctx, as(thu), q.ID, Say{Text: "x", ReplyTo: two.ID})
		w.fails(errs.NotFound, err)
		w.gone = []id.ID{minh}
		w.is(w.sees(lan, q.ID), "one removed(r)")
	})
}

func TestPages(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", exercise)
		var last Comment
		for i := range talkSize + 2 {
			last = w.say(lan, q.ID, 0, fmt.Sprint(i), "")
		}
		talk, err := w.Talk(ctx, as(thu), q.ID, 2)
		w.ok(err)
		if talk.Page != 2 || talk.Pages != 2 || len(talk.Answers) != 2 || talk.Answers[1].ID != last.ID {
			t.Errorf("the second page is %d of %d with %d answers", talk.Page, talk.Pages, len(talk.Answers))
		}
		r := w.say(minh, q.ID, last.ID, "r", "")
		address, page, err := w.Locate(ctx, as(thu), r.ID)
		w.ok(err)
		if address != q.URL() || page != 2 {
			t.Errorf("the reply is on the page %d of %s", page, address)
		}
		for i := range pageSize {
			w.ask(kim, fmt.Sprint(i), ref.Ref{})
		}
		w.say(lan, q.ID, 0, "new", "")
		first, err := w.List(ctx, as(thu), Query{})
		w.ok(err)
		if len(first.Threads) != pageSize || first.Threads[0].Title != "Q" {
			t.Errorf("the first page has %d questions: %s", len(first.Threads), titles(first.Threads))
		}
		next, err := w.List(ctx, as(thu), Query{Before: first.Next})
		w.ok(err)
		if titles(next.Threads) != "0" || next.Next != 0 {
			t.Errorf("the second page is %q and then %s", titles(next.Threads), next.Next)
		}
	})
}

// The questions for a feed are in the order in which people asked them, and an answer changes nothing.
func TestNewest(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		old := w.ask(kim, "old", ref.Ref{})
		w.ask(lan, "lan", ref.Ref{})
		for i := range pageSize {
			w.ask(minh, fmt.Sprint(i), ref.Ref{})
		}
		w.say(lan, old.ID, 0, "new", "")
		first, err := w.Newest(ctx, as(thu), nil, 0)
		w.ok(err)
		if n := len(first.Threads); n != pageSize || first.Threads[0].Title != fmt.Sprint(pageSize-1) || first.Next != first.Threads[n-1].ID {
			t.Errorf("the first page has %d questions, from %q to %s", n, first.Threads[0].Title, first.Next)
		}
		next, err := w.Newest(ctx, as(thu), nil, first.Next)
		w.ok(err)
		if titles(next.Threads) != "lan old" || next.Next != 0 {
			t.Errorf("the second page is %q and then %s", titles(next.Threads), next.Next)
		}
		some, err := w.Newest(ctx, as(thu), []id.ID{kim, lan}, 0)
		w.ok(err)
		if titles(some.Threads) != "lan old" {
			t.Errorf("the questions of two people are %q", titles(some.Threads))
		}
		none, err := w.Newest(ctx, as(thu), []id.ID{}, 0)
		w.ok(err)
		if len(none.Threads) != 0 {
			t.Errorf("the questions of nobody are %q", titles(none.Threads))
		}
	})
}

func TestNamed(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.ask(kim, "One", exercise)
		w.now = w.now.Add(time.Minute)
		_, err := w.Ask(ctx, as(lan), Draft{Title: "Hai", About: exercise, Lang: "vi"})
		w.ok(err)
		w.ask(kim, "Else", ref.Ref{Kind: ref.Concept, Key: "math/rank"})
		for lang, want := range map[string]string{"en": "One Hai", "vi": "Hai One"} {
			list, err := w.Named(ctx, access.Viewer{Lang: lang}, []ref.Ref{exercise}, 5)
			w.ok(err)
			w.is(titles(list), want)
		}
		list, err := w.Named(ctx, access.Viewer{}, nil, 5)
		if len(list) != 0 || err != nil {
			t.Errorf("no thing has the questions %v %v", list, err)
		}

		// Another feature knows which texts name the thing.
		w.now = w.now.Add(time.Minute)
		other := w.ask(minh, "Names it", ref.Ref{})
		closed := w.ask(minh, "Deleted", ref.Ref{})
		w.ok(w.Delete(ctx, as(minh), closed.ID))
		w.opt.Mentions = func(_ context.Context, _ access.Viewer, things []ref.Ref) ([]id.ID, error) {
			if !slices.Equal(things, []ref.Ref{exercise}) {
				t.Errorf("the question is about %v", things)
			}
			return []id.ID{closed.ID, other.ID}, nil
		}
		list, err = w.Named(ctx, access.Viewer{Lang: "en"}, []ref.Ref{exercise}, 5)
		w.ok(err)
		w.is(titles(list), "Names it One Hai")
		w.is(w.lists(kim, Query{About: []ref.Ref{exercise}}), "Names it Hai One")
		list, err = w.Some(ctx, access.Viewer{}, []id.ID{closed.ID, other.ID, list[1].ID, 5})
		w.ok(err)
		w.is(titles(list), "Names it One")
	})
}

func TestNewcomers(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.new = Newcomers{Days: 1, Stayed: 1, Questions: 1, Answers: 2}
		person := id.At(w.now)
		w.names["new"] = person
		q := w.ask(person, "One", ref.Ref{})
		_, err := w.Ask(ctx, as(person), Draft{Title: "Two"})
		w.fails(errs.TooMany, err)
		w.say(person, q.ID, 0, "a", "")
		w.say(person, q.ID, 0, "b", "")
		_, err = w.Say(ctx, as(person), q.ID, Say{Text: "c"})
		w.fails(errs.TooMany, err)
		w.now = w.now.Add(25 * time.Hour)
		w.ask(person, "Two", ref.Ref{})
		w.ask(person, "Three", ref.Ref{})
	})
}

func TestEvents(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		var got []string
		bus := event.NewBus(w.d, nil)
		bus.On("test", []string{"thread.created", "thread.edited", "thread.deleted", "comment.created", "comment.edited", "comment.deleted", "comment.marked"}, func(_ context.Context, e event.Event) error {
			d, err := e.Decode[Details]()
			var about []string
			for _, r := range e.About {
				about = append(about, r.String())
			}
			got = append(got, fmt.Sprintf("%s by %d about %s to %d/%d mentions %d level %d", e.Kind, e.Actor, strings.Join(about, ","), d.Asker, d.AnswerAuthor, d.Mentions, e.Level))
			return err
		})
		q, err := w.Ask(ctx, as(kim), Draft{Title: "Q", Text: "@lan #algebra", About: exercise})
		w.ok(err)
		a := w.say(lan, q.ID, 0, "one", "")
		w.say(minh, q.ID, a.ID, "Yes, @kim", "")
		w.ok(w.Mark(ctx, as(kim), q.ID, a.ID))
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Thread, q.ID), true) }))
		w.ok(w.DeleteComment(ctx, as(lan), a.ID))
		w.ok(w.Delete(ctx, as(kim), q.ID))
		w.ok(bus.Drain(ctx))
		want := []string{
			"thread.created by 1 about user:@lan,tag:algebra,exercise:math/exr:rank to 0/0 mentions [2] level 2",
			"comment.created by 2 about exercise:math/exr:rank to 1/0 mentions [] level 2",
			"comment.created by 3 about user:@kim,exercise:math/exr:rank to 1/2 mentions [1] level 2",
			"comment.marked by 1 about  to 1/0 mentions [] level 2",
			"thread.edited by 0 about user:@lan,tag:algebra,exercise:math/exr:rank to 0/0 mentions [] level 0",
			"comment.deleted by 2 about  to 1/0 mentions [] level 0",
			"thread.deleted by 1 about  to 0/0 mentions [] level 0",
		}
		if !slices.Equal(got, want) {
			t.Errorf("the events are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})
}

// export returns the texts of all files with the data of a person.
func (w *world) export(person id.ID) (all string) {
	w.t.Helper()
	var b bytes.Buffer
	z := archive.New(&b)
	w.ok(w.Export(w.t.Context(), person, z.Folder("discuss")))
	w.ok(z.Close("test"))
	r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	w.ok(err)
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "discuss/") {
			in, err := f.Open()
			w.ok(err)
			text, err := io.ReadAll(in)
			w.ok(err)
			all += string(text)
		}
	}
	return all
}

func TestExportErase(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		q := w.ask(kim, "Q", exercise)
		alone := w.ask(kim, "Alone", exercise)
		a := w.say(kim, q.ID, 0, "mine", Hint)
		w.say(lan, q.ID, a.ID, "r", "")
		mine := w.ask(lan, "Lan", ref.Ref{})
		w.say(kim, mine.ID, 0, "gone", "")
		text := "New."
		_, err := w.Change(ctx, as(kim), q.ID, Change{Text: &text, Version: 1})
		w.ok(err)
		all := w.export(kim)
		for _, want := range []string{"Alone", "New.", "Why?", "mine", "hint", "gone"} {
			if !strings.Contains(all, want) {
				t.Errorf("the export has no %q: %s", want, all)
			}
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		_, err = w.Get(ctx, as(lan), alone.ID)
		w.fails(errs.NotFound, err)
		w.is(w.sees(lan, q.ID), "removed(r)")
		now, err := w.Get(ctx, as(lan), mine.ID)
		w.ok(err)
		if now.Answers != 0 || now.Active != mine.ID {
			t.Errorf("the question of Lan is %+v", now)
		}
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.empty()
	})
}

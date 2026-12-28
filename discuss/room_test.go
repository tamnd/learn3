package discuss

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The things of the tests: an article of Kim, a page with two prompts that had another name before, and a note of Lan with a link.
var (
	article = ref.Of(ref.Article, 7)
	section = ref.Ref{Kind: ref.Section, Key: "math/L1/new"}
	before  = ref.Ref{Kind: ref.Section, Key: "math/L1/old"}
	note    = ref.Of(ref.Note, 8)
)

const secret = "a-long-secret"

// places is the option of the service in the tests.
func (w *world) places(ctx context.Context, spots []Spot) (map[Spot]Place, error) {
	out := map[Spot]Place{}
	v := access.From(ctx)
	for _, s := range spots {
		switch {
		case s == Spot{About: article} && (!w.away || v.User == kim):
			out[s] = Place{Card: ref.Card{Ref: article, Title: "On ranks", URL: "/articles/7", Author: kim}, Title: "On ranks", Audience: access.Everybody}
		case (s.About == section || s.About == before) && (s.N == 1 || s.N == 2):
			out[s] = Place{
				Card:  ref.Card{Ref: section, Title: "Exercises", URL: "/math/L1/new"},
				Title: fmt.Sprintf("Prompt %d", s.N), HTML: fmt.Sprintf("<p>Prompt %d</p>", s.N), Names: []ref.Ref{section, before}, Audience: access.Everybody,
			}
		case s == Spot{About: note} && (v.User == lan || Key(ctx) == secret):
			out[s] = Place{Card: ref.Card{Ref: note, Title: "My note", URL: "/notes/8", Author: lan}, Title: "My note", Quiet: w.quiet[v.User]}
		}
	}
	return out, nil
}

// comment writes in a room, one minute after the last text.
func (w *world) comment(person id.ID, spot Spot, to id.ID, text string) Comment {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	c, err := w.SayIn(w.t.Context(), as(person), spot, Say{Text: text, ReplyTo: to})
	w.ok(err)
	return c
}

// inRoom returns the comments of a room as a person sees them.
func (w *world) inRoom(person id.ID, spot Spot) string {
	w.t.Helper()
	talk, err := w.Room(w.t.Context(), as(person), spot, 1)
	w.ok(err)
	return shown(talk)
}

func TestRoom(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		spot := Spot{About: article}
		empty, err := w.Room(ctx, access.Viewer{}, spot, 1)
		w.ok(err)
		if o := empty.Thread; o.ID != 0 || o.Kind != Under || o.Title != "On ranks" || o.Card == nil || o.Owner != kim || o.URL() != "/talk?about=article%3A"+strings.TrimPrefix(article.String(), "article:") || len(empty.Answers) != 0 {
			t.Errorf("the empty room is %+v", empty)
		}
		_, err = w.SayIn(ctx, access.Viewer{}, spot, Say{Text: "x"})
		w.fails(errs.SignIn, err)
		_, err = w.SayIn(ctx, as(lan), spot, Say{Text: " "})
		w.fails(errs.Invalid, err)
		_, err = w.SayIn(ctx, as(lan), spot, Say{Text: "x", Gives: Hint})
		w.fails(errs.Invalid, err)
		_, err = w.SayIn(ctx, as(lan), Spot{About: ref.Of(ref.Article, 9)}, Say{Text: "x"})
		w.fails(errs.NotFound, err)

		one := w.comment(lan, spot, 0, "one")
		w.comment(minh, spot, 0, "two")
		w.comment(kim, spot, one.ID, "thanks")
		w.helped[ref.Of(ref.Comment, one.ID)] = 0
		w.is(w.inRoom(thu, spot), "one(thanks) two")

		// The routes for comments work as below a question.
		w.is(w.sees(thu, one.Thread), "one(thanks) two")
		w.say(thu, one.Thread, 0, "three", "")
		c, err := w.Edit(ctx, as(lan), one.ID, Edit{Text: "first", Version: 1})
		w.ok(err)
		w.is(c.Text, "first")
		_, err = w.Edit(ctx, as(kim), one.ID, Edit{Text: "mine", Version: 2})
		w.fails(errs.Denied, err)
		address, page, err := w.Locate(ctx, as(thu), one.ID)
		w.ok(err)
		w.is(fmt.Sprint(address, " ", page), spot.URL()+" 1")

		// A room is no question.
		w.is(w.lists(thu, Query{}), "")
		w.is(w.lists(thu, Query{Talks: true}), "")
		w.is(w.lists(thu, Query{About: []ref.Ref{article}}), "")
		w.fails(errs.Denied, w.Delete(ctx, as(kim), one.Thread))
		_, _, err = w.Copy(ctx, ref.Of(ref.Thread, one.Thread))
		w.fails(errs.NotFound, err)
	})
}

func TestRoomOwner(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		spot := Spot{About: article}
		w.fails(errs.Denied, w.Close(ctx, as(lan), spot, true))
		w.fails(errs.Denied, w.Close(ctx, access.Viewer{}, spot, true))
		w.fails(errs.Denied, w.Close(ctx, as(kim), Spot{section, 1}, true))
		w.ok(w.Close(ctx, as(kim), spot, true))
		_, err := w.SayIn(ctx, as(lan), spot, Say{Text: "x"})
		w.fails(errs.Denied, err)
		w.ok(w.Close(ctx, as(kim), spot, false))

		one := w.comment(lan, spot, 0, "one")
		two := w.comment(minh, spot, 0, "two")
		w.fails(errs.Denied, w.DeleteComment(ctx, as(minh), one.ID))
		w.ok(w.DeleteComment(ctx, as(kim), one.ID))
		w.is(w.inRoom(thu, spot), "two")

		w.ok(w.Close(ctx, as(kim), spot, true))
		_, err = w.SayIn(ctx, as(kim), spot, Say{Text: "x", ReplyTo: two.ID})
		w.fails(errs.Denied, err)
		// Its author can still change a text there.
		_, err = w.Edit(ctx, as(minh), two.ID, Edit{Text: "2", Version: 1})
		w.ok(err)
		talk, err := w.Room(ctx, as(thu), spot, 1)
		w.ok(err)
		if !talk.Thread.Closed || shown(talk) != "2" {
			t.Errorf("the closed room is %+v", talk)
		}

		// The asker of a question has no power over the answers.
		q := w.ask(kim, "Q", exercise)
		a := w.say(lan, q.ID, 0, "a", "")
		w.fails(errs.Denied, w.DeleteComment(ctx, as(kim), a.ID))
	})
}

func TestPrompts(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.comment(lan, Spot{before, 2}, 0, "old name")
		c := w.comment(minh, Spot{section, 2}, 0, "new name")
		w.comment(kim, Spot{section, 2}, c.ID, "r")
		w.is(w.inRoom(thu, Spot{section, 2}), "old name new name(r)")
		w.is(w.inRoom(thu, Spot{section, 1}), "")
		_, err := w.Room(ctx, as(thu), Spot{section, 3}, 1)
		w.fails(errs.NotFound, err)
		_, err = w.Room(ctx, as(thu), Spot{section, 0}, 1)
		w.fails(errs.NotFound, err)

		counts, err := w.Counts(ctx, []ref.Ref{section, before})
		w.ok(err)
		w.is(fmt.Sprint(counts), "map[2:3]")

		w.is(w.lists(thu, Query{Talks: true}), "Prompt 2")
		w.comment(lan, Spot{section, 1}, 0, "x")
		w.is(w.lists(thu, Query{Talks: true}), "Prompt 1 Prompt 2")
		l, err := w.List(ctx, as(thu), Query{Talks: true})
		w.ok(err)
		if o := l.Threads[1]; o.Kind != Prompt || o.N != 2 || o.About != section || o.Card.Title != "Exercises" || o.Removed || o.Answers != 2 {
			t.Errorf("the talk in the list is %+v", o)
		}
	})
}

// The thing says who can read its comments, at each time.
func TestRoomAccess(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		c := w.comment(lan, Spot{About: article}, 0, "one")
		card := func(ctx context.Context, person id.ID, x id.ID) string {
			w.t.Helper()
			one := ref.Of(ref.Comment, x)
			cards, err := w.Resolve(ctx, as(person), []ref.Ref{one})
			w.ok(err)
			return cards[one].Title
		}
		w.is(card(ctx, thu, c.ID), "On ranks")
		w.away = true
		w.is(card(ctx, thu, c.ID), "")
		w.is(card(ctx, kim, c.ID), "On ranks")
		_, err := w.Comment(ctx, as(thu), c.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Talk(ctx, as(thu), c.Thread, 1)
		w.fails(errs.NotFound, err)
		// Its author has the text in the export, and can delete it.
		if all := w.export(lan); !strings.Contains(all, `"one"`) || !strings.Contains(all, article.String()) {
			t.Errorf("the export has %s", all)
		}
		w.ok(w.DeleteComment(ctx, as(lan), c.ID))

		n := Spot{About: note}
		_, err = w.SayIn(ctx, as(thu), n, Say{Text: "x"})
		w.fails(errs.NotFound, err)
		open := WithKey(ctx, secret)
		s, err := w.SayIn(open, as(thu), n, Say{Text: "nice"})
		w.ok(err)
		w.is(w.inRoom(lan, n), "nice")
		w.is(card(ctx, lan, s.ID), "My note")
		w.is(card(ctx, minh, s.ID), "")
		_, err = w.Comment(ctx, as(minh), s.ID)
		w.fails(errs.NotFound, err)
		_, err = w.Comment(open, as(minh), s.ID)
		w.ok(err)
		w.ok(w.DeleteComment(ctx, as(lan), s.ID))
	})
}

func TestRoomModeration(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		c := w.comment(lan, Spot{About: article}, 0, "bad")
		one := ref.Of(ref.Comment, c.ID)
		card, text, err := w.Copy(ctx, one)
		w.ok(err)
		w.is(card.Title+" "+text, "On ranks bad")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Hide(tx, one, true) }))
		w.is(w.inRoom(thu, Spot{About: article}), "")
		w.is(w.inRoom(lan, Spot{About: article}), "bad")
		w.away = true
		thread, seen, err := w.Inspect(ctx, "en", one)
		w.ok(err)
		w.is(thread.Title+" "+seen.Text, " bad")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Remove(tx, one) }))
		w.is(w.inRoom(kim, Spot{About: article}), "")
	})
}

func TestRoomEvents(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		var got []string
		bus := event.NewBus(w.d, nil)
		bus.On("test", []string{"comment.created"}, func(_ context.Context, e event.Event) error {
			d, err := e.Decode[Details]()
			got = append(got, fmt.Sprintf("%s %v %d %d %d", d.Kind, e.About, d.Asker, d.AnswerAuthor, e.Level))
			return err
		})
		c := w.comment(lan, Spot{About: article}, 0, "one")
		w.comment(minh, Spot{About: article}, c.ID, "two")
		w.comment(kim, Spot{section, 1}, 0, "three")
		w.comment(lan, Spot{About: note}, 0, "four")
		w.ok(bus.Drain(ctx))
		w.is(strings.Join(got, "\n"), fmt.Sprintf("comments [%[1]s] 1 0 2\ncomments [%[1]s] 1 2 2\ntalk [%s] 0 0 2\ncomments [%s] 2 0 0", article, section, note))
	})
}

// Two people who write the first comment at the same time are in one room.
func TestRoomOnce(t *testing.T) {
	each(t, func(w *world) {
		var wg sync.WaitGroup
		for _, person := range []id.ID{kim, lan, minh, thu} {
			wg.Go(func() {
				if _, err := w.SayIn(w.t.Context(), as(person), Spot{section, 1}, Say{Text: "x"}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		w.is(w.inRoom(thu, Spot{section, 1}), "x x x x")
	})
}

func TestRoomFull(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		spot := Spot{About: article}
		one := w.comment(lan, spot, 0, "one")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec(`WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < ?)
				INSERT INTO discuss_comment (id, thread, reply_to, author, gives, body, html, html_v, lang, version, edited, hidden, deleted)
				SELECT n, ?, 0, ?, '', 'x', '', 0, '', 1, 0, 0, 0 FROM s`, MaxComments-1, one.Thread, minh)
			return err
		}))
		_, err := w.SayIn(ctx, as(thu), spot, Say{Text: "x"})
		w.fails(errs.Denied, err)
		// There is still room for a reply.
		w.comment(kim, spot, one.ID, "r")
	})
}

func TestRoomErase(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		spot := Spot{About: article}
		one := w.comment(lan, spot, 0, "one")
		w.comment(minh, spot, one.ID, "r")
		w.comment(lan, spot, 0, "two")
		w.comment(minh, spot, 0, "three")
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, lan) }))
		w.is(w.inRoom(thu, spot), "removed(r) three")
		w.is(w.export(lan), w.export(thu))
	})
}

// A person can have the right to read the comments and no right to write.
func TestRoomQuiet(t *testing.T) {
	each(t, func(w *world) {
		n, open := Spot{About: note}, WithKey(w.t.Context(), secret)
		s, err := w.SayIn(open, as(thu), n, Say{Text: "one"})
		w.ok(err)
		w.quiet = map[id.ID]bool{thu: true}
		talk, err := w.Room(open, as(thu), n, 1)
		w.ok(err)
		w.is(shown(talk), "one")
		if talk.Thread.May == nil || talk.Thread.May.Answer {
			t.Error("a quiet person has the form")
		}
		_, err = w.SayIn(open, as(thu), n, Say{Text: "two"})
		w.fails(errs.Denied, err)
		_, err = w.SayIn(open, as(thu), n, Say{Text: "two", ReplyTo: s.ID})
		w.fails(errs.Denied, err)
		_, err = w.SayIn(open, as(minh), n, Say{Text: "three"})
		w.ok(err)
		w.is(w.inRoom(lan, n), "one three")
	})
}

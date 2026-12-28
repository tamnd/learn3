package discuss

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

var line, plane = ref.Ref{Kind: ref.Concept, Key: "math/line"}, ref.Ref{Kind: ref.Concept, Key: "math/plane"}

// study says what the things are about: the exercise is about lines. Lan and Minh know what a line is.
func (w *world) study() (hears func()) {
	w.ties = map[ref.Ref][]ref.Ref{exercise: {line}, line: {line}, plane: {plane}}
	w.knows = map[id.ID][]ref.Ref{lan: {line}, minh: {line}}
	b := event.NewBus(w.d, nil)
	w.Subscribe(b)
	return func() {
		w.t.Helper()
		w.ok(b.Drain(w.t.Context()))
	}
}

func TestNear(t *testing.T) {
	each(t, func(w *world) {
		ctx, near := w.t.Context(), Query{Near: true}
		hears := w.study()
		one := w.ask(kim, "One", exercise)
		w.ask(kim, "Two", line)
		w.ask(kim, "Plane", plane)
		w.ask(kim, "None", ref.Ref{})
		hears()
		w.is(w.lists(lan, near), "One Two") // the one that waits for the longest time is the first
		w.is(w.lists(thu, near), "")
		w.is(w.lists(kim, near), "")

		// A question goes away for the person who wrote there, and for everybody when it has a good answer.
		a := w.say(lan, one.ID, 0, "Look at the rows.", "")
		w.is(w.lists(lan, near), "Two")
		w.is(w.lists(minh, near), "One Two")
		w.ok(w.DeleteComment(ctx, as(lan), a.ID))
		w.is(w.lists(lan, near), "One Two")
		a = w.say(lan, one.ID, 0, "Look at the rows again.", "")
		w.ok(w.Mark(ctx, as(kim), one.ID, a.ID))
		w.is(w.lists(minh, near), "Two")

		// The text of a question can name a concept too, and a change of the text counts.
		w.now = w.now.Add(1)
		q, err := w.Ask(ctx, as(thu), Draft{Title: "Three", Text: "A [[line]] or not?"})
		w.ok(err)
		hears()
		w.is(w.lists(lan, near), "Two Three")
		text := "A [[plane]] or not?"
		_, err = w.Change(ctx, as(thu), q.ID, Change{Text: &text, Version: 1})
		w.ok(err)
		hears()
		w.is(w.lists(lan, near), "Two")
		w.knows[lan] = append(w.knows[lan], plane)
		w.is(w.lists(lan, near), "Two Plane Three")

		// Each person gets the questions in their language, and none of people whom they do not want to see.
		v := as(lan)
		v.Lang = "vi"
		l, err := w.List(ctx, v, near)
		w.ok(err)
		w.is(titles(l.Threads), "")
		w.muted[lan] = []id.ID{kim}
		w.is(w.lists(lan, near), "Three")
		w.blocked[thu] = []id.ID{lan}
		w.is(w.lists(lan, near), "")

		_, err = w.List(ctx, access.Viewer{}, near)
		w.fails(errs.SignIn, err)
		w.opt.Known = nil
		_, err = w.List(ctx, as(lan), near)
		w.fails(errs.Off, err)

		// Nothing stays of the questions of a person who leaves, or of a question that is deleted.
		w.ok(w.Delete(ctx, as(thu), q.ID))
		w.ok(w.d.Write(ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		w.ok(w.d.Read(ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM discuss_near")
			if n != 0 {
				t.Errorf("%d rows are left", n)
			}
			return err
		}))
	})
}

func TestNearPages(t *testing.T) {
	each(t, func(w *world) {
		hears := w.study()
		for range pageSize + 2 {
			w.ask(kim, "Q", exercise)
		}
		last := w.ask(kim, "Last", exercise)
		hears()
		l, err := w.List(w.t.Context(), as(lan), Query{Near: true})
		w.ok(err)
		if len(l.Threads) != pageSize || l.Next == 0 {
			t.Fatalf("%d questions, and then %d", len(l.Threads), l.Next)
		}
		w.is(w.lists(lan, Query{Near: true, Before: l.Next}), "Q Q Last")
		if l, err = w.List(w.t.Context(), as(lan), Query{Near: true, Before: last.ID}); err != nil || len(l.Threads) != 0 || l.Next != 0 {
			t.Fatal(l, err)
		}
	})
}

// A question with many concepts must not reach everybody. The concepts of its thing are the first ones.
func TestNearLimit(t *testing.T) {
	each(t, func(w *world) {
		hears := w.study()
		w.ties[plane] = nil
		for i := range 2 * mostNear {
			w.ties[plane] = append(w.ties[plane], ref.Ref{Kind: ref.Concept, Key: "math/" + strings.Repeat("x", i+1)})
		}
		q, err := w.Ask(w.t.Context(), as(kim), Draft{Title: "Many", Text: "The [[plane]]", About: exercise})
		w.ok(err)
		hears()
		w.is(w.lists(lan, Query{Near: true}), "Many")
		w.ok(w.d.Read(w.t.Context(), func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM discuss_near WHERE thread = ?", q.ID)
			if n != mostNear {
				t.Errorf("%d concepts, want %d", n, mostNear)
			}
			return err
		}))
	})
}

func TestOffer(t *testing.T) {
	each(t, func(w *world) {
		hears := w.study()
		offers := func(person id.ID, want string, had ...id.ID) {
			t.Helper()
			q, err := w.Offer(w.t.Context(), as(person), had)
			w.ok(err)
			got := ""
			if q != nil {
				got = q.Title + " of " + q.Author.Handle
			}
			w.is(got, want)
		}
		offers(lan, "")
		one, two := w.ask(kim, "One", exercise), w.ask(kim, "Two", exercise)
		three := w.ask(thu, "Three", exercise)
		hears()
		offers(lan, "One of kim")
		offers(lan, "Two of kim", one.ID)
		offers(thu, "")
		w.say(minh, one.ID, 0, "Perhaps.", "")
		offers(lan, "Two of kim") // nobody answered this one
		offers(lan, "One of kim", two.ID, three.ID)
		offers(lan, "", one.ID, two.ID, three.ID)
		offers(minh, "Two of kim")
		w.blocked[kim] = []id.ID{lan}
		offers(lan, "Three of thu")
	})
}

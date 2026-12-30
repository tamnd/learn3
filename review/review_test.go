package review

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

var (
	kim = access.Viewer{User: 1}
	lan = access.Viewer{User: 2}

	rank   = ref.Ref{Kind: ref.Concept, Key: "math/rank"}
	kernel = ref.Ref{Kind: ref.Concept, Key: "math/kernel"}
	// image is the name that the concept kernel gets in a new edition.
	image = ref.Ref{Kind: ref.Concept, Key: "math/image"}
)

type world struct {
	*Service
	t       *testing.T
	ctx     context.Context
	d       *db.DB
	now     time.Time
	renamed bool
	gone    map[ref.Ref]bool
	notes   map[id.ID][]Sides
	events  []event.Event
}

func each(t *testing.T, fn func(w *world)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, d: d, ctx: t.Context(), now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC), gone: map[ref.Ref]bool{}, notes: map[id.ID][]Sides{}}
		current := func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
			out := map[ref.Ref]ref.Ref{}
			for _, r := range refs {
				switch {
				case w.gone[r] || r.Kind != ref.Concept || r == image && !w.renamed:
				case r == kernel && w.renamed:
					out[r] = image
				default:
					out[r] = r
				}
			}
			return out, nil
		}
		opt := Options{
			Current: current,
			Faces: func(ctx context.Context, lang string, refs ...ref.Ref) (map[ref.Ref]Face, error) {
				now, err := current(ctx, refs...)
				out := map[ref.Ref]Face{}
				for r, n := range now {
					out[r] = Face{Source: n, Title: "Title", Front: "<p>" + n.Key + "</p>", Back: "<p>" + lang + "</p>"}
				}
				return out, err
			},
			Names: func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				out := map[ref.Ref]ref.Ref{}
				for _, r := range refs {
					out[r] = r
					if r == image {
						out[kernel] = r
					}
				}
				return out, nil
			},
			Note: func(_ context.Context, person, note id.ID) ([]Sides, error) {
				if person != kim.User {
					return nil, nil
				}
				return w.notes[note], nil
			},
			Now: func() time.Time { return w.now }, Pace: &pace.Limiter{PerMinute: 1e6, Burst: 1e6},
		}
		var err error
		if w.Service, err = New(d, opt); err != nil {
			t.Fatal(err)
		}
		fn(w)
	}, db.Set{Feature: "review", FS: files}, event.Migrations)
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Errorf("the error is %v, want the kind %v", err, want)
	}
}

func must[T any](w *world) func(T, error) T {
	w.t.Helper()
	return func(x T, err error) T {
		w.t.Helper()
		if err != nil {
			w.t.Fatal(err)
		}
		return x
	}
}

func (w *world) add(sources ...ref.Ref) int {
	w.t.Helper()
	return must[int](w)(w.Add(w.ctx, kim, sources...))
}

func (w *world) plan() Plan {
	w.t.Helper()
	return must[Plan](w)(w.Plan(w.ctx, kim, time.Time{}))
}

func (w *world) all() []Card {
	w.t.Helper()
	list := must[List](w)(w.List(w.ctx, kim, 0)).Cards
	slices.Reverse(list)
	return list
}

func (w *world) answer(c Card, g Grade) Card {
	w.t.Helper()
	list := must[[]Card](w)(w.Answer(w.ctx, kim, Answer{Card: c.ID, Grade: g, Count: c.Reps, Took: 5000}))
	if len(list) != 1 {
		w.t.Fatalf("there are %d cards after one answer", len(list))
	}
	return list[0]
}

// edit changes the cards of note 7, and gives the event to the service.
func (w *world) edit(cards ...Sides) []Card {
	w.t.Helper()
	w.notes[7] = cards
	w.now = w.now.Add(time.Second)
	if err := w.hear(w.ctx, event.Event{Kind: "note.edited", Object: ref.Of(ref.Note, 7), Author: kim.User}); err != nil {
		w.t.Fatal(err)
	}
	return w.all()
}

// told returns the kind and the grade of the last event.
func (w *world) told() string {
	w.t.Helper()
	bus, last := event.NewBus(w.d, nil), ""
	bus.On(w.t.Name()+w.now.String()+id.ID(len(w.events)).String(), []string{"review.done", "review.deleted"}, func(_ context.Context, e event.Event) error {
		last = e.Kind
		if e.Kind == "review.done" {
			x, err := e.Decode[Details]()
			last += " " + x.Grade.String()
			return err
		}
		return nil
	})
	w.events = append(w.events, event.Event{})
	if err := bus.Drain(w.ctx); err != nil {
		w.t.Fatal(err)
	}
	return last
}

func TestAdd(t *testing.T) {
	each(t, func(w *world) {
		if n := w.add(rank, kernel, rank); n != 2 {
			w.t.Errorf("%d cards are new, want 2", n)
		}
		if n := w.add(rank); n != 0 {
			w.t.Errorf("the second time makes %d cards", n)
		}
		w.renamed = true
		if n := w.add(image); n != 0 {
			w.t.Error("a new name makes a second card")
		}
		if has := must[map[ref.Ref]id.ID](w)(w.Has(w.ctx, kim, image, rank)); len(has) != 2 || has[image] == 0 {
			w.t.Errorf("the cards are %v", has)
		}
		if has := must[map[ref.Ref]id.ID](w)(w.Has(w.ctx, access.Viewer{}, rank)); len(has) != 0 {
			w.t.Errorf("a visitor has the cards %v", has)
		}
		_, err := w.Add(w.ctx, kim, ref.Of(ref.Post, 3))
		w.kind(err, errs.NotFound)
		_, err = w.Add(w.ctx, kim)
		w.kind(err, errs.Invalid)
		_, err = w.Add(w.ctx, access.Viewer{}, rank)
		w.kind(err, errs.SignIn)

		card := w.all()[0]
		w.kind(w.Remove(w.ctx, lan, card.ID), errs.NotFound)
		if err := w.Remove(w.ctx, kim, card.ID); err != nil {
			w.t.Fatal(err)
		}
		if got := w.told(); got != "review.deleted" {
			w.t.Errorf("the event is %q", got)
		}
		if n := len(w.all()); n != 1 {
			w.t.Errorf("%d cards are left", n)
		}
	})
}

func TestAnswer(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank)
		first := w.plan().Cards[0]
		if first.State != Fresh || !first.Due.IsZero() {
			w.t.Fatalf("a new card is %+v", first)
		}
		x := w.answer(first, Again)
		if x.State != Learning || x.Due.Sub(w.now) != again*time.Minute || x.Reps != 1 {
			w.t.Errorf("after a wrong answer the card is %+v", x)
		}
		if got := w.told(); got != "review.done again" {
			w.t.Errorf("the event is %q", got)
		}
		// The same answer once more, as from a phone that did not hear that the first one came.
		if y := w.answer(first, Again); y != x {
			w.t.Errorf("the second time changes the card to %+v", y)
		}
		w.now = w.now.Add(6 * time.Minute)
		good := w.answer(x, Good)
		if good.State != Review || good.Due.Sub(w.now) < 12*time.Hour {
			w.t.Errorf("after a good answer the card is %+v", good)
		}
		back := must[Card](w)(w.Undo(w.ctx, kim))
		if back != x {
			w.t.Errorf("the card after the undo is\n%+v, want\n%+v", back, x)
		}
		if got := w.told(); got != "review.done again" {
			w.t.Errorf("the event after the undo is %q", got)
		}
		if back = must[Card](w)(w.Undo(w.ctx, kim)); back != first {
			w.t.Errorf("the card after two undos is\n%+v, want\n%+v", back, first)
		}
		if got := w.told(); got != "review.deleted" {
			w.t.Errorf("the event after two undos is %q", got)
		}
		_, err := w.Undo(w.ctx, kim)
		w.kind(err, errs.Conflict)

		if list := must[[]Card](w)(w.Answer(w.ctx, lan, Answer{Card: first.ID, Grade: Good})); len(list) != 0 {
			w.t.Errorf("another person can answer: %+v", list)
		}
		_, err = w.Answer(w.ctx, kim, Answer{Card: first.ID, Grade: 5})
		w.kind(err, errs.Invalid)
	})
}

// A phone without a network sends its answers later, and with a clock that can be wrong.
func TestLateAnswers(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank)
		card := w.plan().Cards[0]
		then := w.now
		w.now = w.now.Add(48 * time.Hour)
		list := must[[]Card](w)(w.Answer(w.ctx, kim,
			Answer{Card: card.ID, Grade: Again, At: then},
			Answer{Card: card.ID, Grade: Good, Count: 1, At: then.Add(5 * time.Minute)},
			Answer{Card: 99, Grade: Good},
		))
		if len(list) != 1 || list[0].Reps != 2 || !list[0].Last.Equal(then.Add(5*time.Minute)) {
			w.t.Fatalf("the cards are %+v", list)
		}
		x := must[[]Card](w)(w.Answer(w.ctx, kim, Answer{Card: card.ID, Grade: Good, Count: 2, At: w.now.Add(time.Hour)}))[0]
		if !x.Last.Equal(w.now) {
			w.t.Errorf("an answer from the future is at %v", x.Last)
		}
	})
}

func TestPlan(t *testing.T) {
	each(t, func(w *world) {
		var cards []Sides
		for i := range 40 {
			cards = append(cards, Sides{"Question " + id.ID(i+1).String(), "Answer"})
		}
		w.edit(cards...)
		// Ten minutes have place for ten new cards, because each uses the time of four.
		p := w.plan()
		if len(p.Cards) != 10 || p.Rest != 30 {
			w.t.Errorf("the first plan has %d cards, and %d wait", len(p.Cards), p.Rest)
		}
		for _, c := range p.Cards {
			w.answer(c, Good)
		}
		if p = w.plan(); p.Done != 10 || p.Right != 10 {
			w.t.Errorf("after ten good answers, %d cards are done and %d were right", p.Done, p.Right)
		}
		// Each answer took five seconds.
		if p = w.plan(); len(p.Cards) == 0 || p.Rest+len(p.Cards) != 30 {
			w.t.Errorf("the second plan has %d cards, and %d wait", len(p.Cards), p.Rest)
		}
		if err := w.d.Write(w.ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("UPDATE review_log SET took = 60000")
			return err
		}); err != nil {
			w.t.Fatal(err)
		}
		if p = w.plan(); len(p.Cards) != 0 || p.Rest != 30 || p.Next.IsZero() {
			w.t.Errorf("the time is over, and the plan is %+v", p)
		}
		w.now = w.now.Add(time.Second)
		if p = must[Plan](w)(w.Plan(w.ctx, kim, w.now)); len(p.Cards) == 0 {
			w.t.Error("a person cannot go on")
		}
		// After a month there are old cards and new ones.
		w.now = w.now.AddDate(0, 1, 0)
		p = w.plan()
		var states []string
		for _, c := range p.Cards {
			states = append(states, c.State.String()[:1])
		}
		if got := strings.Join(states, ""); !strings.HasPrefix(got, "rrrn") {
			w.t.Errorf("the order is %s", got)
		}
		for i, c := range p.Cards[:3] {
			if i > 0 && w.opt.Scheduler.Recall(c.Memory, w.now) < w.opt.Scheduler.Recall(p.Cards[i-1].Memory, w.now) {
				w.t.Error("the card that the person forgets first is not the first")
			}
		}
		if p = must[Plan](w)(w.Plan(w.ctx, lan, time.Time{})); len(p.Cards) != 0 || p.Rest != 0 {
			w.t.Errorf("another person has the plan %+v", p)
		}
	})
}

func TestAhead(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank)
		c := w.plan().Cards[0]
		for i := range 6 {
			ahead := must[[Easy]time.Duration](w)(w.Ahead(c))
			if ahead[0] != again*time.Minute || !slices.IsSorted(ahead[:]) {
				w.t.Errorf("before answer %d, the times are %v", i+1, ahead)
			}
			if c = w.answer(c, Good); c.Due.Sub(w.now).Hours() < ahead[Good-1].Hours()*.8 {
				w.t.Errorf("answer %d said %v, and the card comes back at %v", i+1, ahead[Good-1], c.Due)
			}
			w.now = c.Due
		}
	})
}

func TestLearningCardsComeBack(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank, kernel)
		x := w.answer(w.plan().Cards[0], Again)
		p := w.plan()
		if len(p.Cards) != 2 || p.Cards[1].ID != x.ID {
			w.t.Errorf("a card that was wrong is not at the end: %+v", p.Cards)
		}
		w.now = w.now.Add(6 * time.Minute)
		if p.Done != 0 {
			w.t.Errorf("a card that comes back counts as done: %+v", p)
		}
		if p = w.plan(); len(p.Cards) != 2 || p.Cards[0].ID != x.ID {
			w.t.Errorf("a card that was wrong is not at the start after some minutes: %+v", p.Cards)
		}
		w.gone[rank] = true
		if p = w.plan(); len(p.Cards) != 1 || p.Cards[0].Source != kernel {
			w.t.Errorf("a card without its source is in the plan: %+v", p.Cards)
		}
	})
}

func TestNotes(t *testing.T) {
	each(t, func(w *world) {
		a, b, c := Sides{"A?", "a"}, Sides{"B?", "b"}, Sides{"C?", "c"}
		list := w.edit(a, b, c)
		if len(list) != 3 || !list[0].Note {
			w.t.Fatalf("the cards are %+v", list)
		}
		known := w.answer(list[1], Good)
		same := func(got []Card, want ...Card) {
			w.t.Helper()
			if len(got) != len(want) {
				w.t.Fatalf("there are %d cards, want %d", len(got), len(want))
			}
			for i, x := range got {
				if x.ID != want[i].ID || x.Memory != want[i].Memory {
					w.t.Errorf("card %d is %+v, want %+v", i+1, x, want[i])
				}
			}
		}
		same(w.edit(c, b, a), list[0], known, list[2])                     // another order
		same(w.edit(a, Sides{"B?", "better"}, c), list[0], known, list[2]) // another answer
		same(w.edit(a, Sides{"Why B?", "better"}, c), list[0], known, list[2])
		same(w.edit(a, Sides{"All", "new"}, c), list[0], known, list[2]) // one is left on each side
		same(w.edit(a, c), list[0], list[2])
		w.kind(w.Remove(w.ctx, kim, list[0].ID), errs.Conflict)
		if p := w.plan(); len(p.Cards) != 2 {
			w.t.Errorf("a card that went away is in the plan: %+v", p.Cards)
		}
		same(w.edit(a, Sides{"All", "new"}, c), list[0], known, list[2]) // back from the bin
		same(w.edit(), nil...)

		job := w.Jobs()[0]
		count := func() int {
			w.t.Helper()
			if err := job.Run(w.ctx); err != nil {
				w.t.Fatal(err)
			}
			return len(must[[]row](w)(w.rows(w.ctx, "person = ?", kim.User)))
		}
		if n := count(); n != 3 {
			w.t.Errorf("the job left %d cards too early", n)
		}
		w.now = w.now.AddDate(0, 0, 31)
		if n := count(); n != 0 {
			w.t.Errorf("the job left %d cards", n)
		}
	})
}

func TestFaces(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank)
		w.edit(Sides{"What is **it**?", "A $x$."})
		cards := w.all()
		w.gone[kernel] = true
		cards = append(cards, Card{ID: 5, Source: kernel})
		v := kim
		v.Lang = "vi"
		faces := must[map[id.ID]Face](w)(w.Faces(w.ctx, v, doc.View{}, cards...))
		if len(faces) != 2 || faces[cards[0].ID].Back != "<p>vi</p>" || !strings.Contains(faces[cards[1].ID].Front, "<strong>it</strong>") || !strings.Contains(faces[cards[1].ID].Back, "x") {
			w.t.Errorf("the faces are %+v", faces)
		}
	})
}

func TestSettings(t *testing.T) {
	each(t, func(w *world) {
		if x := must[Settings](w)(w.Settings(w.ctx, kim)); x != (Settings{Minutes: usualMinutes}) {
			w.t.Errorf("the usual settings are %+v", x)
		}
		must[Settings](w)(w.Set(w.ctx, kim, Change{Minutes: new(20)}))
		if x := must[Settings](w)(w.Set(w.ctx, kim, Change{Zone: new("Asia/Ho_Chi_Minh")})); x != (Settings{Minutes: 20, Zone: "Asia/Ho_Chi_Minh"}) {
			w.t.Errorf("the settings are %+v", x)
		}
		for _, c := range []Change{{Minutes: new(0)}, {Minutes: new(1000)}, {Zone: new("Local")}, {Zone: new("../etc/passwd")}, {Zone: new("Mars/Base")}} {
			_, err := w.Set(w.ctx, kim, c)
			w.kind(err, errs.Invalid)
		}
	})
}

func TestDay(t *testing.T) {
	at := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, x := range []struct{ zone, now, start, end string }{
		{"", "2027-03-01T09:00:00Z", "2027-03-01T04:00:00Z", "2027-03-02T04:00:00Z"},
		{"", "2027-03-01T03:59:00Z", "2027-02-28T04:00:00Z", "2027-03-01T04:00:00Z"},
		{"Asia/Ho_Chi_Minh", "2027-03-01T20:00:00Z", "2027-02-28T21:00:00Z", "2027-03-01T21:00:00Z"},
		{"Europe/Berlin", "2027-03-28T10:00:00Z", "2027-03-28T02:00:00Z", "2027-03-29T02:00:00Z"},
		{"Europe/Berlin", "2027-03-27T10:00:00Z", "2027-03-27T03:00:00Z", "2027-03-28T02:00:00Z"}, // a day with 23 hours
	} {
		start, end := Settings{Zone: x.zone}.day(at(x.now))
		if !start.Equal(at(x.start)) || !end.Equal(at(x.end)) {
			t.Errorf("%s in %q: the day goes from %v to %v", x.now, x.zone, start.UTC(), end.UTC())
		}
	}
}

func TestErase(t *testing.T) {
	each(t, func(w *world) {
		w.add(rank)
		w.answer(w.all()[0], Good)
		must[Settings](w)(w.Set(w.ctx, kim, Change{Minutes: new(20)}))
		if err := w.hear(w.ctx, event.Event{Kind: "account.erased", Author: kim.User}); err != nil {
			w.t.Fatal(err)
		}
		if x := must[Settings](w)(w.Settings(w.ctx, kim)); len(w.all()) != 0 || x.Minutes != usualMinutes {
			w.t.Error("something is left")
		}
	})
}

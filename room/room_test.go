package room

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

const (
	kim id.ID = 1 + iota
	lan
	minh
	thu // is not in the group
)

const (
	circle id.ID = 100
	class  id.ID = 101
)

var names = map[id.ID]string{kim: "Kim", lan: "Lan", minh: "Minh", thu: "Thu"}

type world struct {
	*Service
	t      *testing.T
	hub    *live.Hub
	clock  atomic.Int64      // in milliseconds
	in     []id.ID           // the members of both groups
	hidden map[id.ID][]id.ID // who does not see whom
	stop   id.ID             // who may not write
}

func (w *world) now() time.Time { return time.UnixMilli(w.clock.Load()).UTC() }

func (w *world) wait(d time.Duration) { w.clock.Add(d.Milliseconds()) }

// until waits for the hub, which hears a call through the database.
func (w *world) until(ok func(there []live.Visit) bool, room id.ID) {
	w.t.Helper()
	for range 5000 {
		if ok(w.hub.Visits(room)) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	w.t.Fatalf("in the room there are %v", w.hub.Visits(room))
}

func (w *world) ok(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) kind(err error, want errs.Kind) {
	w.t.Helper()
	if err == nil || errs.KindOf(err) != want {
		w.t.Fatalf("got the error %v, want the kind %v", err, want)
	}
}

func as(p id.ID) access.Viewer { return access.Viewer{User: p} }

func each(t *testing.T, fn func(w *world)) {
	sets := []db.Set{event.Migrations, access.Migrations, {Feature: "room", FS: files}}
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		w := &world{t: t, in: []id.ID{kim, lan, minh}, hidden: map[id.ID][]id.ID{}}
		ids, err := id.NewSource(1, nil)
		w.ok(err)
		w.clock.Store(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC).UnixMilli())
		w.hub = live.NewHub(d, live.Options{Log: slog.New(slog.DiscardHandler), Now: w.now})
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- w.hub.Run(ctx) }()
		defer func() {
			stop()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
		for !w.hub.Running() {
			time.Sleep(time.Millisecond)
		}
		w.Service, err = New(d, Options{
			Group: func(_ context.Context, v access.Viewer, x id.ID) (ref.Card, error) {
				if !slices.Contains(w.in, v.User) {
					return ref.Card{}, errs.New(errs.Denied, "only for members")
				}
				return ref.Card{Ref: ref.Of(ref.Group, x), Title: "Topology", URL: "/groups/" + x.String()}, nil
			},
			Members: func(_ context.Context, _ access.Viewer, _ id.ID, people []id.ID) (out []access.Person, err error) {
				for _, p := range people {
					if slices.Contains(w.in, p) {
						out = append(out, access.Person{ID: p, Name: names[p]})
					}
				}
				return out, nil
			},
			Hidden: func(_ context.Context, p id.ID) ([]id.ID, error) { return w.hidden[p], nil },
			Live:   func() *live.Hub { return w.hub },
			MayWrite: func(_ context.Context, v access.Viewer) error {
				if v.User == w.stop {
					return errs.New(errs.Denied, "stopped")
				}
				return nil
			},
			Pace: &pace.Limiter{PerMinute: 1000, Burst: 1000}, IDs: ids, Now: w.now,
		})
		w.ok(err)
		fn(w)
	}, sets...)
}

func (w *world) start(p id.ID) Room {
	w.t.Helper()
	x, err := w.Start(w.t.Context(), as(p), circle, Draft{})
	w.ok(err)
	return x
}

func (w *world) stay(p, room id.ID, doing string) Room {
	w.t.Helper()
	x, err := w.Stay(w.t.Context(), as(p), room, doing)
	w.ok(err)
	w.until(func(there []live.Visit) bool { return slices.Contains(there, live.Visit{Person: p, Word: doing}) }, room)
	return x
}

func (w *world) leave(p, room id.ID) Room {
	w.t.Helper()
	x, err := w.Leave(w.t.Context(), as(p), room)
	w.ok(err)
	w.until(func(there []live.Visit) bool {
		return !slices.ContainsFunc(there, func(x live.Visit) bool { return x.Person == p })
	}, room)
	return x
}

// who returns the people of the open room of the group, as a person sees them.
func (w *world) who(p id.ID) string {
	w.t.Helper()
	x, open, err := w.Open(w.t.Context(), as(p), circle)
	w.ok(err)
	if !open {
		return "no room"
	}
	return guests(x)
}

func guests(x Room) string {
	var out []string
	for _, g := range x.People {
		out = append(out, g.Person.Name+" "+g.Doing)
	}
	return strings.Join(out, ", ")
}

func (w *world) same(got, want any) {
	w.t.Helper()
	if got != want {
		w.t.Fatalf("got %v, want %v", got, want)
	}
}

// Each moment belongs to one part of the clock: the work first, and then the break, again and again.
func TestClock(t *testing.T) {
	began := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	r := Room{Began: began, Work: 25, Rest: 5}
	for _, c := range []struct {
		after, starts, ends time.Duration
		rest                bool
	}{
		{-time.Second, 0, 25, false}, // the clock of another process can be a little behind
		{0, 0, 25, false},
		{25*time.Minute - time.Millisecond, 0, 25, false},
		{25 * time.Minute, 25, 30, true},
		{30*time.Minute - time.Millisecond, 25, 30, true},
		{30 * time.Minute, 30, 55, false},
		{24 * time.Hour, 24 * 60, 24*60 + 25, false},
	} {
		want := Part{c.rest, began.Add(c.starts * time.Minute), began.Add(c.ends * time.Minute)}
		if got := r.At(began.Add(c.after)); got != want {
			t.Errorf("after %v: %v, want %v", c.after, got, want)
		}
	}
}

func TestTogether(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.same(w.who(kim), "no room")
		x := w.start(kim)
		w.same(x.Work*100+x.Rest, 2505)
		w.same(x.Group.Title, "Topology")
		// The room is open, and a person is in it after the first call.
		w.same(w.who(lan), "")
		w.same(guests(w.stay(kim, x.ID, Read)), "Kim read")

		// The second person who starts a room comes into the same one, with the clock of the first.
		y, err := w.Start(ctx, as(lan), circle, Draft{Work: 50, Rest: 10})
		w.ok(err)
		w.same(y.ID, x.ID)
		w.same(y.Work, 25)
		w.same(guests(y), "Kim read")
		w.same(guests(w.stay(lan, x.ID, Cards)), "Kim read, Lan cards")
		w.same(w.stay(minh, x.ID, Notes).Most, 3)
		w.stay(lan, x.ID, Exercises)
		w.same(w.who(minh), "Kim read, Lan exercises, Minh notes")
		if _, err := w.Stay(ctx, as(lan), x.ID, "sleep"); errs.KindOf(err) != errs.Invalid {
			t.Errorf("a wrong word gives %v", err)
		}

		// People who blocked each other do not see each other, and the others see both.
		w.hidden[kim], w.hidden[lan] = []id.ID{lan}, []id.ID{kim}
		w.same(w.who(kim), "Kim read, Minh notes")
		w.same(guests(w.stay(lan, x.ID, Exercises)), "Lan exercises, Minh notes")
		w.same(w.who(minh), "Kim read, Lan exercises, Minh notes")

		// A person who left the group is not there any more.
		w.in = []id.ID{kim, lan}
		w.same(w.who(kim), "Kim read")
		_, err = w.Stay(ctx, as(minh), x.ID, Notes)
		w.kind(err, errs.NotFound)

		// Another group has its own room.
		if _, open, err := w.Open(ctx, as(kim), class); open || err != nil {
			t.Errorf("the other group has a room: %v, %v", open, err)
		}

		// The one who leaves sees the room as it is then. The last one closes it.
		for range 20 {
			w.wait(2 * time.Minute)
			w.stay(lan, x.ID, Exercises)
		}
		y = w.leave(lan, x.ID)
		w.same(y.Ended, w.now())
		w.same(y.Minutes(), 40)
		w.same(y.Most, 3)
		w.same(w.who(kim), "no room")
		_, err = w.Stay(ctx, as(kim), x.ID, Read)
		w.kind(err, errs.Conflict)
		y, err = w.Get(ctx, as(kim), x.ID)
		w.ok(err)
		w.same(y.Ended, w.now())
		w.same(guests(y), "")
		// To leave two times changes nothing.
		w.wait(time.Hour)
		y = w.leave(lan, x.ID)
		w.same(y.Minutes(), 40)
	})
}

// A process that started a moment ago does not know the others, so a person who leaves does not close the room.
func TestStart(t *testing.T) {
	each(t, func(w *world) {
		x := w.start(kim)
		w.leave(kim, x.ID)
		w.same(w.who(kim), "")
	})
}

// A person who leaves does not close the room for the others.
func TestLeave(t *testing.T) {
	each(t, func(w *world) {
		x := w.start(kim)
		w.stay(kim, x.ID, Read)
		w.stay(lan, x.ID, Read)
		y := w.leave(kim, x.ID)
		w.same(guests(y), "Lan read")
		w.same(y.Ended.IsZero(), true)
		w.same(w.who(kim), "Lan read")
	})
}

// A room that nobody calls is over after a while, and its end is the last call. No job has to run for this.
func TestSilence(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		x := w.start(kim)
		for range 10 {
			w.wait(time.Minute)
			w.stay(kim, x.ID, Read)
		}
		last := w.now()
		w.wait(Patience)
		w.same(w.who(kim), "") // the hub forgot the person, but a page can still come back
		w.wait(time.Second)
		w.same(w.who(kim), "no room")
		_, err := w.Stay(ctx, as(kim), x.ID, Read)
		w.kind(err, errs.Conflict)
		past, card, err := w.Past(ctx, as(lan), circle)
		w.ok(err)
		w.same(len(past), 1)
		w.same(card.Title, "Topology")
		w.same(past[0].Ended, last)
		w.same(past[0].Minutes(), 10)
		w.same(past[0].Most, 1)

		y := w.start(lan)
		if y.ID == x.ID {
			t.Error("the room that is over opens again")
		}
		// The end stays when the next room opens.
		x, err = w.Get(ctx, as(lan), x.ID)
		w.ok(err)
		w.same(x.Ended, last)
	})
}

// A page that a person forgot calls for days, but the room ends after some hours.
func TestLife(t *testing.T) {
	each(t, func(w *world) {
		x := w.start(kim)
		for w.now().Before(x.Began.Add(Life - 2*time.Minute)) {
			w.wait(2 * time.Minute)
			w.stay(kim, x.ID, Read)
		}
		w.wait(x.Began.Add(Life).Sub(w.now()))
		_, err := w.Stay(w.t.Context(), as(kim), x.ID, Read)
		w.kind(err, errs.Conflict)
		w.same(w.who(kim), "no room")
	})
}

func TestPast(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		for range shown + 2 {
			x := w.start(kim)
			w.wait(time.Minute)
			w.stay(kim, x.ID, Read)
			w.leave(kim, x.ID)
		}
		w.start(kim)
		past, _, err := w.Past(ctx, as(kim), circle)
		w.ok(err)
		w.same(len(past), shown)
		for _, x := range past {
			if x.Ended.IsZero() {
				t.Error("the open room is in the list of the past")
			}
		}
		if !slices.IsSortedFunc(past, func(a, b Room) int { return b.Began.Compare(a.Began) }) {
			t.Error("the newest room is not the first one")
		}
	})
}

func TestWrong(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		for _, d := range []Draft{
			{Work: MinWork - 1}, {Work: MaxWork + 1}, {Work: -1}, {Rest: -1}, {Rest: MaxRest + 1},
			{Address: "http://call.example/a"}, {Address: "javascript:alert(1)"}, {Address: "call"}, {Address: "https://"}, {Address: "https://call.example/" + strings.Repeat("a", MaxAddress)},
		} {
			_, err := w.Start(ctx, as(kim), circle, d)
			w.kind(err, errs.Invalid)
		}
		w.same(w.who(kim), "no room")
		x, err := w.Start(ctx, as(kim), circle, Draft{Work: MaxWork, Rest: 1, Address: "https://call.example/a?b=1"})
		w.ok(err)
		w.same(x.Address, "https://call.example/a?b=1")

		// A person who is not in the group, a visitor, and a person whom a moderator stopped.
		for p, kind := range map[id.ID]errs.Kind{thu: errs.Denied, 0: errs.SignIn} {
			_, err := w.Start(ctx, as(p), circle, Draft{})
			w.kind(err, kind)
			_, _, err = w.Open(ctx, as(p), circle)
			w.kind(err, kind)
			_, _, err = w.Past(ctx, as(p), circle)
			w.kind(err, kind)
		}
		_, err = w.Get(ctx, as(thu), x.ID)
		w.kind(err, errs.NotFound)
		_, err = w.Leave(ctx, as(thu), x.ID)
		w.kind(err, errs.NotFound)
		_, err = w.Get(ctx, as(0), x.ID)
		w.kind(err, errs.SignIn)
		_, err = w.Get(ctx, as(kim), 12345)
		w.kind(err, errs.NotFound)
		w.stop = lan
		_, err = w.Start(ctx, as(lan), class, Draft{})
		w.kind(err, errs.Denied)
		w.stay(lan, x.ID, Read) // the person can still learn with the others
	})
}

// Two people press the button at the same time.
func TestSameTime(t *testing.T) {
	each(t, func(w *world) {
		var rooms [8]Room
		var bad [8]error
		var wg sync.WaitGroup
		for i := range rooms {
			wg.Go(func() { rooms[i], bad[i] = w.Start(w.t.Context(), as(kim+id.ID(i%3)), circle, Draft{}) })
		}
		wg.Wait()
		for i := range rooms {
			w.ok(bad[i])
			w.same(rooms[i].ID, rooms[0].ID)
		}
	})
}

// The rooms of a group go with the group.
func TestGone(t *testing.T) {
	each(t, func(w *world) {
		ctx := w.t.Context()
		w.start(kim)
		y, err := w.Start(ctx, as(kim), class, Draft{})
		w.ok(err)
		w.ok(w.db.Write(ctx, func(tx *db.Tx) error {
			return event.Append(tx, event.Event{Kind: "group.deleted", Object: ref.Of(ref.Group, circle)}, nil)
		}))
		bus := event.NewBus(w.db, slog.New(slog.DiscardHandler))
		w.Subscribe(bus)
		w.ok(bus.Drain(ctx))
		w.same(w.who(kim), "no room")
		past, _, err := w.Past(ctx, as(kim), circle)
		w.ok(err)
		w.same(len(past), 0)
		_, err = w.Get(ctx, as(kim), y.ID)
		w.ok(err)
	})
}

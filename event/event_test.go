package event_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func add(t *testing.T, d *db.DB, kinds ...string) {
	t.Helper()
	err := d.Write(t.Context(), func(tx *db.Tx) error {
		for _, k := range kinds {
			if err := event.Append(tx, event.Event{Kind: k}, nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// list is a reader that remembers the kinds.
type list struct {
	mu   sync.Mutex
	seen []string
	fail func(event.Event) error
}

func (l *list) read(_ context.Context, e event.Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail != nil {
		if err := l.fail(e); err != nil {
			return err
		}
	}
	l.seen = append(l.seen, e.Kind)
	return nil
}

func (l *list) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.seen)
}

func TestDrain(t *testing.T) {
	type details struct{ Chapter int }
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		want := event.Event{
			Kind: "note.created", Actor: 1, Object: ref.Of(ref.Note, 5), Author: 2, Audience: access.In(7),
			About: []ref.Ref{{Kind: ref.Statement, Key: "math/thm:rank-nullity"}, {Kind: ref.Concept, Key: "math/kernel"}},
			At:    time.UnixMilli(1_700_000_000_000).UTC(),
		}
		err := d.Write(t.Context(), func(tx *db.Tx) error { return event.Append(tx, want, details{6}) })
		if err != nil {
			t.Fatal(err)
		}
		stop := errors.New("stop")
		err = d.Write(t.Context(), func(tx *db.Tx) error {
			if err := event.Append(tx, event.Event{Kind: "never"}, nil); err != nil {
				return err
			}
			return stop
		})
		if !errors.Is(err, stop) {
			t.Fatal(err)
		}
		b := event.NewBus(d, quiet)
		var got []event.Event
		b.On("one", []string{"note.created", "never"}, func(_ context.Context, e event.Event) error { got = append(got, e); return nil })
		var all list
		b.On("all", nil, all.read)
		if err := b.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d events, want 1", len(got))
		}
		g := got[0]
		if g.Kind != want.Kind || g.Actor != 1 || g.Object != want.Object || g.Author != 2 || g.Audience != want.Audience || !slices.Equal(g.About, want.About) || !g.At.Equal(want.At) {
			t.Errorf("got %+v, want %+v", g, want)
		}
		if v, err := g.Decode[details](); err != nil || v.Chapter != 6 {
			t.Errorf("Decode = %v, %v", v, err)
		}

		many := make([]string, 250) // more than two batches
		for i := range many {
			many[i] = fmt.Sprint("k", i)
		}
		add(t, d, many...)
		if err := b.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(all.seen, append([]string{"note.created"}, many...)) {
			t.Errorf("the events are not complete or not in order: %d", len(all.seen))
		}
		if n, err := b.Clean(t.Context(), time.Now().Add(time.Hour)); err != nil || n != 251 {
			t.Errorf("Clean = %d, %v", n, err)
		}
		add(t, d, "last")
		if err := b.Drain(t.Context()); err != nil || all.seen[len(all.seen)-1] != "last" {
			t.Errorf("after Clean, the reader misses an event: %v", err)
		}
	}, event.Migrations)
}

// A transaction takes a number first and commits last. No reader may skip its event.
func TestLateCommit(t *testing.T) {
	d := dbtest.Postgres(t, event.Migrations)
	b := event.NewBus(d, quiet)
	var l list
	b.On("l", nil, l.read)
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- d.Write(context.Background(), func(tx *db.Tx) error {
			err := event.Append(tx, event.Event{Kind: "slow"}, nil)
			close(started)
			<-finish
			return err
		})
	}()
	<-started
	add(t, d, "fast")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := b.Drain(ctx); err == nil {
		t.Error("Drain ended although a transaction is open")
	}
	if len(l.seen) != 0 {
		t.Errorf("the reader got %v before the older transaction ended", l.seen)
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := b.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(l.seen, []string{"slow", "fast"}) {
		t.Errorf("got %v", l.seen)
	}
}

// Two buses, as in two processes, share the work. Each event has one of them.
func TestTwoProcesses(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		var l list
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		for range 2 {
			b := event.NewBus(d, quiet)
			b.On("l", nil, l.read)
			wg.Go(func() { _ = b.Run(ctx) })
		}
		var want []string
		for i := range 30 {
			k := fmt.Sprint("k", i)
			want = append(want, k)
			add(t, d, k)
		}
		for i := 0; len(l.get()) < len(want) && i < 1000; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		wg.Wait()
		if got := l.get(); !slices.Equal(got, want) {
			t.Errorf("got %v", got)
		}
	}, event.Migrations)
}

// The clock of this test is not real, so the long waits take no time.
func TestErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := dbtest.SQLite(t, event.Migrations)
		b := event.NewBus(d, quiet)
		broken := true
		var tries []time.Time
		bad := &list{fail: func(e event.Event) error {
			if e.Kind == "bad" && broken {
				tries = append(tries, time.Now())
				if len(tries) == 2 {
					panic("a fault")
				}
				return errors.New("no")
			}
			return nil
		}}
		good := &list{}
		b.On("bad", nil, bad.read)
		b.On("good", nil, good.read)
		add(t, d, "a", "bad", "z")
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { _ = b.Run(ctx); close(done) }()

		time.Sleep(10 * time.Second)
		if !slices.Equal(good.get(), []string{"a", "bad", "z"}) {
			t.Errorf("the good reader waits for the bad one: %v", good.get())
		}
		if !slices.Equal(bad.get(), []string{"a"}) {
			t.Errorf("the bad reader got %v", bad.get())
		}
		time.Sleep(90 * time.Minute)
		if !slices.Equal(bad.get(), []string{"a", "z"}) {
			t.Errorf("after 90 minutes the bad reader got %v", bad.get())
		}
		cancel()
		<-done
		if len(tries) != 20 {
			t.Fatalf("%d tries, want 20", len(tries))
		}
		for i, want := range []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 5 * time.Minute, 5 * time.Minute} {
			if got := tries[i+1].Sub(tries[i]); got < want || got > want+time.Second {
				t.Errorf("wait %d is %v, want %v", i+1, got, want)
			}
		}
		st, err := b.Status(t.Context())
		if err != nil || len(st) != 2 || st[0] != (event.Status{Reader: "bad", Failed: 1}) || st[1] != (event.Status{Reader: "good"}) {
			t.Errorf("Status = %+v, %v", st, err)
		}
		if n, err := b.Retry(t.Context()); n != 0 || err == nil {
			t.Errorf("Retry = %d, %v while the fault is there", n, err)
		}
		broken = false
		if n, err := b.Retry(t.Context()); n != 1 || err != nil {
			t.Errorf("Retry = %d, %v", n, err)
		}
	})
}

// TestBusy writes many events in a short time. The reader gets the first one at once and the others together, and none of them waits long.
func TestBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := dbtest.SQLite(t, event.Migrations)
		b := event.NewBus(d, quiet)
		var late []time.Duration
		var at []time.Time
		b.On("all", nil, func(_ context.Context, e event.Event) error {
			late, at = append(late, time.Since(e.At)), append(at, time.Now())
			return nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { _ = b.Run(ctx); close(done) }()
		time.Sleep(time.Second)
		for range 100 {
			add(t, d, "a")
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(time.Second)
		cancel()
		<-done
		if len(late) != 100 {
			t.Fatalf("the reader got %d events, want 100", len(late))
		}
		if late[0] > 5*time.Millisecond {
			t.Errorf("the first event waited %v", late[0])
		}
		if most := slices.Max(late); most > 110*time.Millisecond {
			t.Errorf("an event waited %v", most)
		}
		if looks := len(slices.Compact(at)); looks > 15 {
			t.Errorf("the reader looked %d times for the events of one second", looks)
		}
	})
}

func TestDrainSaysError(t *testing.T) {
	d := dbtest.SQLite(t, event.Migrations)
	b := event.NewBus(d, quiet)
	b.On("x", nil, func(context.Context, event.Event) error { return errors.New("no") })
	add(t, d, "a")
	if err := b.Drain(t.Context()); err == nil {
		t.Error("Drain hides the error of a reader")
	}
	err := d.Write(t.Context(), func(tx *db.Tx) error { return event.Append(tx, event.Event{Actor: id.ID(1)}, nil) })
	if err == nil {
		t.Error("an event with no kind is accepted")
	}
}

// TestForget looks at the names of concepts, which can be words of a person who is gone.
func TestForget(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		b := event.NewBus(d, quiet)
		now := time.Now()
		err := d.Write(t.Context(), func(tx *db.Tx) error {
			for _, e := range []event.Event{
				{Kind: "note.created", Author: 1, At: now.Add(-48 * time.Hour)},
				{Kind: "note.created", Author: 2, At: now.Add(-48 * time.Hour)},
				{Kind: "note.created", Author: 1, At: now.Add(-time.Hour)},
				{Kind: "account.erased", Author: 1, At: now.Add(-time.Hour)},
			} {
				if e.Kind == "note.created" {
					e.About = []ref.Ref{{Kind: ref.Concept, Key: "my-secret"}}
				}
				if err := event.Append(tx, e, nil); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n, err := b.Forget(t.Context(), now.Add(-24*time.Hour)); err != nil || n != 1 {
			t.Errorf("%d events lost their concepts, %v", n, err)
		}
		if err := d.Read(t.Context(), func(tx *db.Tx) error {
			left, err := tx.All[int]("SELECT seq FROM event WHERE about <> '' ORDER BY seq")
			if !slices.Equal(left, []int{2, 3}) {
				t.Errorf("the events %v have concepts", left)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}, event.Migrations)
}

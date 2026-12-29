package event

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/tamnd/learn3/db"
)

const (
	batch    = 100
	lease    = 30 * time.Second
	maxTries = 20
	rest     = 100 * time.Millisecond // between two looks of a reader on a busy site
)

// Bus brings events to readers.
type Bus struct {
	db      *db.DB
	log     *slog.Logger
	poll    time.Duration // finds the events of other processes
	holder  string        // the name of this process in the table
	readers []*reader
}

type reader struct {
	name  string
	kinds []string
	fn    func(context.Context, Event) error
}

// NewBus returns a bus with no readers.
func NewBus(d *db.DB, log *slog.Logger) *Bus {
	if log == nil {
		log = slog.Default()
	}
	poll := time.Second
	if d.Dialect().Name() == "sqlite" {
		poll = 10 * time.Second // the other processes are commands of the host only
	}
	return &Bus{db: d, log: log, poll: poll, holder: rand.Text()}
}

// On adds a reader for some kinds of events. With no kinds, the reader gets all events.
//
// The name is stored with the position of the reader, so it must not change in a later version. The function can get an event a second time, for example after a crash, and must give the same result then. When it returns an error, only this reader waits and tries again. After 20 errors the event goes to a list of failed events, and the reader continues.
//
// Call On before Run.
func (b *Bus) On(name string, kinds []string, fn func(context.Context, Event) error) {
	if slices.ContainsFunc(b.readers, func(r *reader) bool { return r.name == name }) {
		panic("event: two readers have the name " + name)
	}
	b.readers = append(b.readers, &reader{name, kinds, fn})
}

// Run brings events to the readers until the context ends. With more processes on one database, each reader works in one of them at a time.
func (b *Bus) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for _, r := range b.readers {
		wg.Go(func() { b.follow(ctx, r) })
	}
	<-ctx.Done() // also when there is nothing to do
	wg.Wait()
	b.release()
	return ctx.Err()
}

// release gives the readers free, so that the next process does not wait for the end of the lease.
func (b *Bus) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := b.db.Exec(ctx, "UPDATE event_reader SET holder = '', until = 0 WHERE holder = ?", b.holder); err != nil {
		b.log.Warn("event: release the readers", "err", err)
	}
}

func (b *Bus) follow(ctx context.Context, r *reader) {
	for ctx.Err() == nil {
		// Take the channel before the read, so that an event between the two wakes this loop.
		start, changed := time.Now(), b.db.Changed(topic)
		more, wait, err := b.step(ctx, r)
		if err != nil && ctx.Err() == nil {
			b.log.Error("event: reader stopped for a moment", "reader", r.name, "err", err)
			wait = max(wait, time.Second)
		}
		if more {
			continue
		}
		if wait > 0 {
			changed = nil // a new event does not make the wait after an error shorter
		} else {
			wait = b.poll
		}
		select {
		case <-ctx.Done():
		case <-changed:
			// On a busy site the reader takes the events of a short time together. The first event after a quiet time does not wait.
			select {
			case <-ctx.Done():
			case <-time.After(time.Until(start.Add(rest))):
			}
		case <-time.After(wait):
		}
	}
}

// position is the row of a reader.
type position struct {
	XID    int64 `db:"xid"`
	Seq    int64
	Tries  int
	Holder string
	Until  time.Time
}

// step takes the lease and handles one batch. It returns more when there can be another batch, and wait after an error of the function.
func (b *Bus) step(ctx context.Context, r *reader) (more bool, wait time.Duration, err error) {
	pos, ok, err := b.take(ctx, r.name)
	if err != nil || !ok {
		return false, 0, err
	}
	list, err := b.read(ctx, pos)
	if err != nil || len(list) == 0 {
		return false, 0, err
	}
	start := time.Now()
	moved := false
	for _, v := range list {
		e, err := v.event()
		if err == nil && (len(r.kinds) == 0 || slices.Contains(r.kinds, e.Kind)) {
			err = call(ctx, r.fn, e)
		}
		if ctx.Err() != nil {
			// The program stops. The event counts as not done, also when the function returned nil.
			return false, 0, b.save(context.WithoutCancel(ctx), r.name, pos, moved)
		}
		if err != nil {
			pos.Tries++
			if pos.Tries < maxTries {
				b.log.Warn("event: a reader failed and will try again", "reader", r.name, "event", e.Kind, "seq", e.Seq, "try", pos.Tries, "err", err)
				return false, pause(pos.Tries), b.save(ctx, r.name, pos, true)
			}
			b.log.Error("event: a reader gave up on an event", "reader", r.name, "event", e.Kind, "seq", e.Seq, "err", err)
			if err := b.fail(ctx, r.name, e.Seq, err); err != nil {
				return false, 0, err
			}
		}
		pos.XID, pos.Seq, pos.Tries, moved = v.XID, v.Seq, 0, true
		if time.Since(start) > lease/3 {
			return true, 0, b.save(ctx, r.name, pos, true)
		}
	}
	return len(list) == batch, 0, b.save(ctx, r.name, pos, true)
}

// pause is the wait after an error.
func pause(tries int) time.Duration {
	steps := []time.Duration{time.Second, 5 * time.Second, 30 * time.Second, 5 * time.Minute}
	return steps[min(tries, len(steps))-1]
}

func call(ctx context.Context, fn func(context.Context, Event) error, e Event) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return fn(ctx, e)
}

// take returns the position of a reader when this process has it or can take it.
func (b *Bus) take(ctx context.Context, name string) (pos position, ok bool, err error) {
	const q = "SELECT xid, seq, tries, holder, until FROM event_reader WHERE name = ?"
	var list []position
	err = b.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[position](q, name)
		return err
	})
	if err != nil {
		return pos, false, err
	}
	now := time.Now()
	if len(list) == 1 {
		p := list[0]
		if p.Holder == b.holder && p.Until.Sub(now) > lease/2 {
			return p, true, nil
		}
		if p.Holder != b.holder && p.Holder != "" && p.Until.After(now) {
			return pos, false, nil
		}
	}
	// Many readers write at the same time into this small table. In transactions of Write, Postgres sees collisions between them that are not there.
	if len(list) == 0 {
		if _, err := b.db.Exec(ctx, "INSERT INTO event_reader (name, xid, seq, tries, holder, until) VALUES (?, 0, 0, 0, '', 0) ON CONFLICT (name) DO NOTHING", name); err != nil {
			return pos, false, err
		}
	}
	n, err := b.db.Exec(ctx, "UPDATE event_reader SET holder = ?, until = ? WHERE name = ? AND (holder = ? OR holder = '' OR until <= ?)", b.holder, now.Add(lease), name, b.holder, now)
	if err != nil || n == 0 {
		return pos, false, err
	}
	err = b.db.Read(ctx, func(tx *db.Tx) (err error) {
		pos, err = tx.One[position](q, name)
		return err
	})
	return pos, err == nil, err
}

// read returns the next events. On Postgres, an event of a later transaction can commit first. So the order is the transaction and then the number, and events wait until all older transactions have ended.
func (b *Bus) read(ctx context.Context, pos position) (list []row, err error) {
	q := "SELECT " + columns + " FROM event WHERE (xid, seq) > (?, ?) ORDER BY xid, seq LIMIT ?"
	if b.db.Dialect().Name() == "postgres" {
		q = "SELECT " + columns + " FROM event WHERE (xid, seq) > (?, ?) AND xid < pg_snapshot_xmin(pg_current_snapshot())::text::bigint ORDER BY xid, seq LIMIT ?"
	}
	err = b.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row](q, pos.XID, pos.Seq, batch)
		return err
	})
	return list, err
}

var errLost = errors.New("another process has this reader now")

func (b *Bus) save(ctx context.Context, name string, pos position, needed bool) error {
	if !needed {
		return nil
	}
	n, err := b.db.Exec(ctx, "UPDATE event_reader SET xid = ?, seq = ?, tries = ? WHERE name = ? AND holder = ?", pos.XID, pos.Seq, pos.Tries, name, b.holder)
	if err == nil && n == 0 {
		return errLost
	}
	return err
}

func (b *Bus) fail(ctx context.Context, name string, seq int64, cause error) error {
	return b.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO event_failed (reader, seq, error, at) VALUES (?, ?, ?, ?) ON CONFLICT (reader, seq) DO UPDATE SET error = excluded.error, at = excluded.at", name, seq, cause.Error(), time.Now())
		return err
	})
}

// Drain handles all events that exist now and returns when each reader is done. It is for tests and for commands that end. It returns the first error of a function.
func (b *Bus) Drain(ctx context.Context) error {
	for {
		busy := false
		for _, r := range b.readers {
			w, err := b.behind(ctx, r.name)
			if err != nil {
				return err
			}
			if w.Behind == 0 {
				continue
			}
			busy = true
			_, wait, err := b.step(ctx, r)
			if err != nil {
				return err
			}
			if wait > 0 {
				return fmt.Errorf("event: the reader %s failed, see the log", r.name)
			}
		}
		if !busy {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}

// waiting is what a reader did not handle yet.
type waiting struct {
	Behind int
	Since  time.Time
}

func (b *Bus) behind(ctx context.Context, name string) (w waiting, err error) {
	err = b.db.Read(ctx, func(tx *db.Tx) (err error) {
		w, err = tx.One[waiting]("SELECT COUNT(*) AS behind, COALESCE(MIN(at), 0) AS since FROM event WHERE (xid, seq) > (COALESCE((SELECT xid FROM event_reader WHERE name = ?), 0), COALESCE((SELECT seq FROM event_reader WHERE name = ?), 0))", name, name)
		return err
	})
	return w, err
}

// Status is the state of one reader, for the page of the host.
type Status struct {
	Reader string
	Behind int       // events that it did not handle yet
	Since  time.Time // when the oldest of them happened, zero when there is none
	Failed int       // events that it gave up on
}

// Status returns the state of all readers.
func (b *Bus) Status(ctx context.Context) ([]Status, error) {
	var out []Status
	for _, r := range b.readers {
		w, err := b.behind(ctx, r.name)
		if err != nil {
			return nil, err
		}
		s := Status{Reader: r.name, Behind: w.Behind, Since: w.Since}
		err = b.db.Read(ctx, func(tx *db.Tx) (err error) {
			s.Failed, err = tx.One[int]("SELECT COUNT(*) FROM event_failed WHERE reader = ?", r.name)
			return err
		})
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// Retry gives the failed events to their readers again, and returns how many succeeded. It returns the errors of the others.
func (b *Bus) Retry(ctx context.Context) (done int, err error) {
	var all []error
	for _, r := range b.readers {
		var list []row
		err := b.db.Read(ctx, func(tx *db.Tx) (err error) {
			list, err = tx.All[row]("SELECT "+columns+" FROM event WHERE seq IN (SELECT seq FROM event_failed WHERE reader = ?) ORDER BY xid, seq", r.name)
			return err
		})
		if err != nil {
			return done, err
		}
		for _, v := range list {
			e, err := v.event()
			if err == nil {
				err = call(ctx, r.fn, e)
			}
			if err != nil {
				all = append(all, fmt.Errorf("reader %s, event %d: %w", r.name, v.Seq, err))
				continue
			}
			err = b.db.Write(ctx, func(tx *db.Tx) error {
				_, err := tx.Exec("DELETE FROM event_failed WHERE reader = ? AND seq = ?", r.name, v.Seq)
				return err
			})
			if err != nil {
				return done, err
			}
			done++
		}
	}
	return done, errors.Join(all...)
}

// Clean deletes the events before a time. It keeps the failed ones.
func (b *Bus) Clean(ctx context.Context, before time.Time) (n int64, err error) {
	err = b.db.Write(ctx, func(tx *db.Tx) (err error) {
		n, err = tx.Exec("DELETE FROM event WHERE at < ? AND seq NOT IN (SELECT seq FROM event_failed)", before)
		return err
	})
	return n, err
}

// Forget takes the concepts out of the events before a time whose author deleted the account, because the name of a concept can be words from a private note. The readers need the concepts, so the time must be some hours ago. A failed event keeps them until it is done.
func (b *Bus) Forget(ctx context.Context, before time.Time) (int64, error) {
	return b.db.Exec(ctx, "UPDATE event SET about = '' WHERE about <> '' AND at < ? AND author IN (SELECT author FROM event WHERE kind = 'account.erased') AND seq NOT IN (SELECT seq FROM event_failed)", before)
}

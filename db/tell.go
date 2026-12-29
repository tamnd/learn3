package db

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// MaxTell is the largest number of bytes of a text for Tell. Postgres takes no longer one.
const MaxTell = 7000

// Herald is for a dialect whose database brings a text to all programs that use it. Without it, a text reaches only this process.
type Herald interface {
	// Tell sends texts to all of them.
	Tell(ctx context.Context, d *sql.DB, list []Told) error
	// Hear calls ready when it listens, and then fn for each text, until the context ends or the connection breaks.
	Hear(ctx context.Context, d *sql.DB, name string, ready func(), fn func(text string)) error
}

// Told is a text for those who hear a name.
type Told struct{ Name, Text string }

type hearer struct {
	name string
	fn   func(string)
}

// Tell sends a short text to everybody who hears the name, when the transaction commits. On Postgres it reaches all processes with this database, and on SQLite only this one. Nothing stores the text, and it is lost when the program ends at this moment, so it is for things that a program can also find out in another way.
func (t *Tx) Tell(name, text string) error {
	if len(text) > MaxTell {
		return errLong
	}
	t.After(func() { t.db.say(Told{name, text}) })
	return nil
}

var errLong = fmt.Errorf("db: a text for Tell has at most %d bytes", MaxTell)

// Tell is Tx.Tell without a transaction, for a text about something that the database does not have.
func (d *DB) Tell(name, text string) error {
	if len(text) > MaxTell {
		return errLong
	}
	d.say(Told{name, text})
	return nil
}

// say gives a text to the sender. Postgres lets only one transaction with a text commit at a time, in all its databases. So the texts do not go with the transactions of the callers, and one sender takes all that wait.
func (d *DB) say(t Told) {
	h, ok := d.dialect.(Herald)
	if !ok {
		d.tell(t.Name, t.Text)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.outbox = append(d.outbox, t)
	if !d.sending {
		d.sending = true
		d.sender.Go(func() { d.send(h) })
	}
}

// send works until no text waits.
func (d *DB) send(h Herald) {
	for {
		d.mu.Lock()
		n := min(len(d.outbox), 500)
		list := d.outbox[:n:n]
		d.outbox = d.outbox[n:]
		if n == 0 {
			d.outbox, d.sending = nil, false
		}
		d.mu.Unlock()
		if n == 0 {
			return
		}
		if err := d.sendList(h, list); err != nil {
			slog.Warn("db: signals did not go out", "count", n, "err", err)
		}
	}
}

// sendList tries three times, because a signal can also end the stream of a person who lost a right. When only the answer of the database got lost, the texts go out twice, and this does no harm.
func (d *DB) sendList(h Herald, list []Told) error {
	var err error
	for try := range 3 {
		time.Sleep(time.Duration(try) * time.Second)
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		err = h.Tell(ctx, d.write, list)
		stop()
		if err == nil {
			return nil
		}
	}
	return err
}

func (d *DB) tell(name, text string) {
	d.mu.Lock()
	list := slices.Clone(d.hearers)
	d.mu.Unlock()
	for _, h := range list {
		if h.name == name {
			h.fn(text)
		}
	}
}

// Hear calls ready when it listens, and then fn for each text that Tell sends with this name. It returns when the context ends or when the connection to the database breaks. The texts that come between two calls of Hear are lost.
func (d *DB) Hear(ctx context.Context, name string, ready func(), fn func(text string)) error {
	if h, ok := d.dialect.(Herald); ok {
		return h.Hear(ctx, d.read, name, ready, fn)
	}
	me := &hearer{name, fn}
	d.mu.Lock()
	d.hearers = append(d.hearers, me)
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.hearers = slices.DeleteFunc(d.hearers, func(h *hearer) bool { return h == me })
	}()
	ready()
	<-ctx.Done()
	return ctx.Err()
}

package db

import (
	"context"
	"database/sql"
	"slices"
)

// MaxTell is the largest number of bytes of a text for Tell. Postgres takes no longer one.
const MaxTell = 7000

// Herald is for a dialect whose database brings a text to all programs that use it. Without it, a text reaches only this process.
type Herald interface {
	// Tell sends the text when the transaction commits.
	Tell(ctx context.Context, tx *sql.Tx, name, text string) error
	// Hear calls ready when it listens, and then fn for each text, until the context ends or the connection breaks.
	Hear(ctx context.Context, d *sql.DB, name string, ready func(), fn func(text string)) error
}

type hearer struct {
	name string
	fn   func(string)
}

// Tell sends a short text to everybody who hears the name, when the transaction commits. On Postgres it reaches all processes with this database, and on SQLite only this one. Nothing stores the text, so it is for things that a program can also find out in another way.
func (t *Tx) Tell(name, text string) error {
	if h, ok := t.db.dialect.(Herald); ok {
		return t.db.dialect.Translate(h.Tell(t.ctx, t.tx, name, text))
	}
	t.After(func() { t.db.tell(name, text) })
	return nil
}

// Tell is Tx.Tell without a transaction, for a text about something that the database does not have.
func (d *DB) Tell(ctx context.Context, name, text string) error {
	h, ok := d.dialect.(Herald)
	if !ok {
		d.tell(name, text)
		return nil
	}
	t, err := d.write.BeginTx(ctx, nil)
	if err != nil {
		return d.dialect.Translate(err)
	}
	defer t.Rollback()
	if err := h.Tell(ctx, t, name, text); err != nil {
		return d.dialect.Translate(err)
	}
	return d.commit(ctx, t)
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

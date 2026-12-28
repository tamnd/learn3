// Package db runs the same SQL on SQLite and on Postgres.
//
// A query uses "?" for a parameter. It can use the token {{in ids}} or {{in texts}} after a column name, with a list as the parameter:
//
//	tx.All[Post]("SELECT id, body FROM post_post WHERE author {{in ids}} ORDER BY id DESC", ids)
//
// The token {{rows ids}} makes a table of a list of ids, with the column v.
//
// These conventions keep the two databases equal:
//
//   - A column is never NULL. Zero or an empty text means "none".
//   - A time is an integer, in milliseconds of UTC. A time.Time in Go is converted, and the zero time is 0.
//   - A bool is the integer 0 or 1.
//   - A parameter is compared with a column, and not with a number. In "? > 0" Postgres makes the parameter a 32-bit number, and a time does not fit.
//   - All write transactions are serializable, so a write transaction can read, decide and write.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/tamnd/learn3/errs"
)

// Dialect has the differences between the databases.
type Dialect interface {
	// Name is "sqlite" or "postgres".
	Name() string
	// Rewrite changes the parameters and the tokens of a query.
	Rewrite(query string) string
	// List makes the parameter for {{in ids}}, {{in texts}} and {{rows ids}}.
	List(v any) (any, error)
	// Schema changes the tokens of a migration.
	Schema(ddl string) string
	// LockMigrations stops a second process from migrating at the same time.
	LockMigrations(ctx context.Context, tx *sql.Tx) error
	// Retry reports whether the transaction can succeed when it runs again.
	Retry(err error) bool
	// Translate gives an error of the database its kind.
	Translate(err error) error
}

// Driver opens a database. The package of a driver registers it.
type Driver interface {
	Dialect() Dialect
	// Open returns a pool for reading and a pool for writing. They can be the same pool.
	Open(ctx context.Context, url string) (read, write *sql.DB, err error)
}

var (
	driversMu sync.RWMutex
	drivers   = map[string]Driver{}
)

// Register adds a driver for a scheme of the address, as "sqlite".
func Register(scheme string, d Driver) {
	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[scheme] = d
}

// DB is an open database.
type DB struct {
	dialect     Dialect
	read, write *sql.DB
	queries     sync.Map      // query text to its rewritten text
	turn        chan struct{} // held by the writer when there is only one, and nil when there can be more
	strict      bool

	mu      sync.Mutex
	waiting map[string]chan struct{}
	hearers []*hearer
}

// Open opens "sqlite:/path/to/file.db" or "postgres://user:password@host/name". The program must import the package of the driver.
func Open(ctx context.Context, url string) (*DB, error) {
	scheme, _, ok := strings.Cut(url, ":")
	if !ok {
		return nil, fmt.Errorf("db: the address %q has no scheme, as in sqlite:learn3.db", url)
	}
	driversMu.RLock()
	d := drivers[scheme]
	driversMu.RUnlock()
	if d == nil {
		return nil, fmt.Errorf("db: no driver for %q, import github.com/tamnd/learn3/db/sqlite or github.com/tamnd/learn3/db/postgres", scheme)
	}
	r, w, err := d.Open(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", scheme, err)
	}
	o := &DB{dialect: d.Dialect(), read: r, write: w}
	if w.Stats().MaxOpenConnections == 1 {
		o.turn = make(chan struct{}, 1)
	}
	return o, nil
}

// Dialect returns the dialect of the open database.
func (d *DB) Dialect() Dialect { return d.dialect }

// Close closes the database.
func (d *DB) Close() error {
	if d.read == d.write {
		return d.write.Close()
	}
	return errors.Join(d.read.Close(), d.write.Close())
}

// Ping checks that the database answers.
func (d *DB) Ping(ctx context.Context) error { return d.read.PingContext(ctx) }

// Read runs fn in a transaction that only reads. All queries in it see the same state.
//
// Do not call Read or Write inside fn, also not through another service. Each transaction has a connection, and there are only some of them. When many callers have one and wait for a second one, all of them wait forever.
func (d *DB) Read(ctx context.Context, fn func(*Tx) error) error {
	if err := d.alone(); err != nil {
		return err
	}
	opt := &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}
	if d.read != d.write {
		opt.Isolation = sql.LevelDefault
	}
	t, err := d.read.BeginTx(ctx, opt)
	if err != nil {
		return d.dialect.Translate(err)
	}
	defer t.Rollback()
	if err := fn(&Tx{ctx: ctx, tx: t, db: d}); err != nil {
		return err
	}
	return d.commit(ctx, t)
}

const maxTries = 12

// Write runs fn in a transaction and commits it when fn returns nil.
//
// The database can ask for a second try, and then fn runs again. So fn must not have an effect outside the transaction. Use Tx.After for such an effect.
//
// Do not call Write or Read inside fn. SQLite has one writer, so a second Write would wait for the first. For Read, see there.
func (d *DB) Write(ctx context.Context, fn func(*Tx) error) error {
	if err := d.alone(); err != nil {
		return err
	}
	for try := 1; ; try++ {
		after, err := d.writeOnce(ctx, fn)
		if err == nil {
			for _, f := range after {
				f()
			}
			return nil
		}
		if try == maxTries || !d.dialect.Retry(err) {
			return err
		}
		wait := time.Duration(rand.Int64N(int64(time.Millisecond) << min(try, 7)))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (d *DB) writeOnce(ctx context.Context, fn func(*Tx) error) ([]func(), error) {
	if d.turn != nil {
		// Those who wait on a channel go in the order they came. A pool of database/sql takes any of them, and then some wait very long.
		select {
		case d.turn <- struct{}{}:
			defer func() { <-d.turn }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	opt := &sql.TxOptions{Isolation: sql.LevelSerializable}
	t, err := d.write.BeginTx(ctx, opt)
	if err != nil {
		return nil, d.dialect.Translate(err)
	}
	defer t.Rollback()
	tx := &Tx{ctx: ctx, tx: t, db: d, writes: true}
	if err := fn(tx); err != nil {
		return nil, err
	}
	if err := d.commit(ctx, t); err != nil {
		return nil, err
	}
	return tx.after, nil
}

// Strict makes Read and Write return an error when the caller is in a transaction already. The look at the stack takes time, so this is for tests.
func (d *DB) Strict() { d.strict = true }

func (d *DB) alone() error {
	if !d.strict {
		return nil
	}
	pc := make([]uintptr, 200)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)]) // without alone and its caller
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, "/db.(*DB).Read") || strings.HasSuffix(f.Function, "/db.(*DB).writeOnce") {
			return fmt.Errorf("db: a transaction in a transaction:\n%s", debug.Stack())
		}
		if !more {
			return nil
		}
	}
}

// commit gives the error of the context when the context ended the transaction. The package database/sql says only that the transaction is done, and then a normal stop looks like a fault.
func (d *DB) commit(ctx context.Context, t *sql.Tx) error {
	err := t.Commit()
	if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
		return ctx.Err()
	}
	return d.dialect.Translate(err)
}

// Changed returns a channel that closes at the next Notify with the same name.
func (d *DB) Changed(name string) <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.waiting[name]
	if !ok {
		c = make(chan struct{})
		if d.waiting == nil {
			d.waiting = map[string]chan struct{}{}
		}
		d.waiting[name] = c
	}
	return c
}

// Notify wakes those who wait on Changed in this process. Call it from Tx.After.
func (d *DB) Notify(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.waiting[name]; ok {
		close(c)
		delete(d.waiting, name)
	}
}

func (d *DB) rewrite(query string) string {
	if q, ok := d.queries.Load(query); ok {
		return q.(string)
	}
	q := d.dialect.Rewrite(query)
	d.queries.Store(query, q)
	return q
}

// Tx is an open transaction.
type Tx struct {
	ctx    context.Context
	tx     *sql.Tx
	db     *DB
	writes bool
	after  []func()
}

// Context returns the context of the transaction.
func (t *Tx) Context() context.Context { return t.ctx }

// DB returns the database of the transaction.
func (t *Tx) DB() *DB { return t.db }

// Writes reports whether the transaction can write.
func (t *Tx) Writes() bool { return t.writes }

// After runs fn when the transaction has committed. It does not run after a rollback.
func (t *Tx) After(fn func()) { t.after = append(t.after, fn) }

// Exec runs a statement and returns the number of rows that it changed.
func (t *Tx) Exec(query string, args ...any) (int64, error) {
	a, err := t.args(args)
	if err != nil {
		return 0, err
	}
	res, err := t.tx.ExecContext(t.ctx, t.db.rewrite(query), a...)
	if err != nil {
		return 0, t.fail(query, err)
	}
	return res.RowsAffected()
}

// Raw gives the standard transaction, for a feature that needs a function of one database.
func (t *Tx) Raw() *sql.Tx { return t.tx }

func (t *Tx) fail(query string, err error) error {
	err = t.db.dialect.Translate(err)
	if errs.KindOf(err) != errs.Internal || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w in %q", err, strings.Join(strings.Fields(query), " "))
}

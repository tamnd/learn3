package db

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/tamnd/learn3/errs"
)

// Share returns a context whose Reads and Snapshots, one after the other, use one transaction. The first of them starts it. For a request that asks many services this saves the start and the end of a transaction each time, and on Postgres each of them is a message to the server.
//
// The transaction also keeps the small answers of All and One. The state does not change in it, so the same question has the same answer, and services that do not know each other often ask the same: is this person in this group?
//
// It differs from Snapshot in two ways. A Write or an Exec with this context is allowed: it ends the transaction first, and the next Read starts a new one and sees what was written. And two goroutines can use the context: when one of them reads, the other one gets a transaction of its own.
//
// After done, each Read has its own transaction again. Call it before something slow, as sending the answer to a client, because the transaction keeps a connection.
func (d *DB) Share(ctx context.Context) (shared context.Context, done func()) {
	s := &share{db: d, ctx: ctx}
	return context.WithValue(ctx, shareKey{d}, s), s.end
}

type shareKey struct{ of *DB }

func (d *DB) sharing(ctx context.Context) *share {
	s, _ := ctx.Value(shareKey{d}).(*share)
	return s
}

type share struct {
	db  *DB
	ctx context.Context // of the request. A Read can have a shorter one, and the transaction lives longer than that Read

	mu    sync.Mutex // for the fields below. Nobody holds it while a Read runs
	tx    *opened
	busy  bool // a Read uses tx
	old   bool // tx must end when that Read ends
	ended bool
}

// read runs fn in the shared transaction. It returns false when fn needs a transaction of its own.
func (s *share) read(ctx context.Context, fn func(*opened) error) (ok bool, err error) {
	if !s.take() {
		return false, nil
	}
	whole := false
	defer func() { s.give(whole) }()
	if err := ctx.Err(); err != nil {
		whole = true
		return true, err
	}
	if s.tx == nil {
		t, err := s.db.open(s.ctx)
		if err != nil {
			return true, err
		}
		t.kept = map[asked]any{}
		s.tx = t
	}
	t := s.tx
	if err := fn(t); err != nil {
		whole = !t.failed && errs.KindOf(err) != errs.Internal // "there is no such note" is not a fault of the database
		return true, err
	}
	if t.failed {
		return true, s.db.commit(ctx, t.Tx) // fn did not report the error, but on Postgres the commit does
	}
	whole = true
	return true, nil
}

// take reserves the transaction for one Read. Until give, only that Read uses the field tx.
func (s *share) take() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || s.busy {
		return false
	}
	s.busy = true
	return true
}

// give ends the reservation. After a fault or a panic nobody knows the state of the transaction, so whole is false and the transaction ends.
func (s *share) give(whole bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy = false
	if !whole || s.old {
		s.close()
	}
}

// pause ends the transaction, and the next Read starts a new one. When another goroutine reads in it, it ends after that Read, and until then the other Reads have their own transactions.
func (s *share) pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy {
		s.old = true
		return
	}
	s.close()
}

func (s *share) end() {
	s.mu.Lock()
	s.ended = true
	s.mu.Unlock()
	s.pause()
}

func (s *share) close() {
	if s.tx != nil {
		_ = s.tx.Rollback() // it has only read
	}
	s.tx, s.old = nil, false
}

// keepRows is the largest answer that a shared transaction keeps.
const keepRows = 100

// asked is a question to the database.
type asked struct {
	result reflect.Type
	query  string
	args   string
	all    bool
}

// asks returns the key for the answer to a query. It returns false when the transaction does not keep it.
func (t *Tx) asks[T any](query string, all bool, args []any) (asked, bool) {
	result := reflect.TypeFor[T]()
	if t.open == nil || t.open.kept == nil || t.ctx.Err() != nil || !plainValue(result) {
		return asked{}, false
	}
	list, err := t.args(args)
	if err != nil {
		return asked{}, false // the query itself reports it
	}
	var b strings.Builder
	for _, a := range list {
		fmt.Fprintf(&b, "%#v,", a)
	}
	return asked{result, query, b.String(), all}, true
}

// plainValue reports whether a copy of a value of this type has nothing in common with the value, so nobody can change an answer that was kept.
func plainValue(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct:
		if t == timeType {
			return true
		}
		for i := range t.NumField() {
			if !plainValue(t.Field(i).Type) {
				return false
			}
		}
		return true
	case reflect.Array:
		return plainValue(t.Elem())
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return false
	}
	return true
}

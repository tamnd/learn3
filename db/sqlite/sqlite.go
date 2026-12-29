// Package sqlite registers the driver for SQLite under the scheme "sqlite". It needs no cgo.
//
// The address is "sqlite:" and a file, as sqlite:/var/lib/learn3/learn3.db. With "?sync=full" each commit waits for the disk. Without it, a loss of power can lose the last commits, but it cannot damage the file.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"

	"modernc.org/sqlite"
	lib "modernc.org/sqlite/lib"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
)

func init() { db.Register("sqlite", engine{}) }

type engine struct{}

func (engine) Dialect() db.Dialect { return dialect{} }

func (engine) Open(ctx context.Context, addr string) (read, write *sql.DB, err error) {
	file, query, _ := strings.Cut(strings.TrimPrefix(addr, "sqlite:"), "?")
	if file == "" || file == ":memory:" {
		return nil, nil, errors.New("the address needs a file, as sqlite:learn3.db")
	}
	opt, err := url.ParseQuery(query)
	if err != nil {
		return nil, nil, err
	}
	sync := "normal"
	switch opt.Get("sync") {
	case "", "normal":
	case "full":
		sync = "full"
	default:
		return nil, nil, fmt.Errorf("sync=%s is not normal or full", opt.Get("sync"))
	}
	pragmas := []string{"busy_timeout(5000)", "journal_mode(wal)", "synchronous(" + sync + ")", "foreign_keys(1)", "cache_size(-32000)", "mmap_size(268435456)", "temp_store(memory)"}

	write, err = open(ctx, file, "immediate", pragmas)
	if err != nil {
		return nil, nil, err
	}
	write.SetMaxOpenConns(1)
	read, err = open(ctx, file, "deferred", append(pragmas, "query_only(1)"))
	if err != nil {
		write.Close()
		return nil, nil, err
	}
	n := max(4, runtime.GOMAXPROCS(0))
	read.SetMaxOpenConns(n)
	read.SetMaxIdleConns(n)
	read.SetConnMaxIdleTime(5 * time.Minute)
	return read, write, nil
}

func open(ctx context.Context, file, lock string, pragmas []string) (*sql.DB, error) {
	q := url.Values{"_txlock": {lock}, "_pragma": pragmas}
	u := url.URL{Scheme: "file", Opaque: (&url.URL{Path: file}).EscapedPath(), RawQuery: q.Encode()}
	c, err := connect(u.String())
	if err != nil {
		return nil, err
	}
	d := sql.OpenDB(c)
	if err := d.PingContext(ctx); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

type dialect struct{}

func (dialect) Name() string { return "sqlite" }

func (dialect) Rewrite(q string) string {
	return db.Replace(q, func() string { return "?" }, func(name string) string {
		switch name {
		case "in ids", "in texts":
			return "IN (SELECT value FROM json_each(?))"
		case "rows ids":
			return "(SELECT value AS v FROM json_each(?))"
		case "hold":
			return "" // there is only one writer
		}
		return "{{" + name + "}}"
	})
}

func (dialect) List(v any) (any, error) {
	b, err := json.Marshal(v, json.FormatNilSliceAsNull(false))
	return string(b), err
}

func (dialect) Schema(ddl string) string {
	return strings.NewReplacer("{{id}}", "INTEGER PRIMARY KEY", "{{int}}", "INTEGER", "{{real}}", "REAL", "{{bytes}}", "BLOB", "{{strict}}", "STRICT").Replace(ddl)
}

// LockMigrations does nothing, because a write transaction already has the only lock.
func (dialect) LockMigrations(context.Context, *sql.Tx) error { return nil }

func (dialect) Retry(err error) bool {
	e, ok := errors.AsType[*sqlite.Error](err)
	return ok && (e.Code()&0xff == lib.SQLITE_BUSY || e.Code()&0xff == lib.SQLITE_LOCKED)
}

func (dialect) Translate(err error) error {
	e, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return err
	}
	switch e.Code() {
	case lib.SQLITE_CONSTRAINT_UNIQUE, lib.SQLITE_CONSTRAINT_PRIMARYKEY:
		return errs.Wrap(errs.Conflict, err, "this exists already")
	case lib.SQLITE_CONSTRAINT_FOREIGNKEY:
		return errs.Wrap(errs.NotFound, err, "the thing that this belongs to does not exist")
	}
	return err
}

// Backup writes a complete copy of the open database to a new file. The server can continue to run.
func Backup(ctx context.Context, addr, to string) error {
	r, w, err := engine{}.Open(ctx, addr)
	if err != nil {
		return err
	}
	defer w.Close()
	defer r.Close()
	_, err = w.ExecContext(ctx, "VACUUM INTO ?", to)
	return err
}

// Check reads a complete file and returns an error when it is damaged. It does not change the file.
func Check(ctx context.Context, file string) error {
	d, err := open(ctx, file, "deferred", []string{"query_only(1)"})
	if err != nil {
		return err
	}
	defer d.Close()
	var text string
	if err := d.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&text); err != nil {
		return fmt.Errorf("sqlite: %s: %w", file, err)
	}
	if text != "ok" {
		return fmt.Errorf("sqlite: %s is damaged: %s", file, text)
	}
	return nil
}

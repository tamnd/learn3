// Package postgres registers the driver for Postgres 15 and later under the schemes "postgres" and "postgresql".
//
// The parameter pool_max_conns of the address is the largest number of connections that the program opens, as in postgres://learn3@localhost/learn3?pool_max_conns=10. Without it, the number is 20.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib" // the driver "pgx"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
)

func init() {
	db.Register("postgres", driver{})
	db.Register("postgresql", driver{})
}

type driver struct{}

func (driver) Dialect() db.Dialect { return dialect{} }

// poolSize is the largest number of connections when the address does not say it. A new server of Postgres permits 100 in total.
const poolSize = 20

// pool takes the parameter pool_max_conns out of an address. It is not for the server, and other programs that use pgx have it with the same name.
func pool(addr string) (string, int, error) {
	u, err := url.Parse(addr)
	if err != nil {
		return "", 0, errors.New("the address of the database is not good") // the text of err can have the password
	}
	q := u.Query()
	size := q.Get("pool_max_conns")
	if size == "" {
		return addr, poolSize, nil
	}
	n, err := strconv.Atoi(size)
	if err != nil || n < 1 {
		return "", 0, errors.New("pool_max_conns in the address of the database is a number from 1")
	}
	q.Del("pool_max_conns")
	u.RawQuery = q.Encode()
	return u.String(), n, nil
}

func (driver) Open(ctx context.Context, addr string) (read, write *sql.DB, err error) {
	addr, size, err := pool(addr)
	if err != nil {
		return nil, nil, err
	}
	d, err := sql.Open("pgx", addr)
	if err != nil {
		return nil, nil, err
	}
	d.SetMaxOpenConns(size)
	d.SetMaxIdleConns((size + 1) / 2)
	d.SetConnMaxIdleTime(5 * time.Minute)
	if err := d.PingContext(ctx); err != nil {
		d.Close()
		return nil, nil, err
	}
	return d, d, nil
}

type dialect struct{}

func (dialect) Name() string { return "postgres" }

func (dialect) Rewrite(q string) string {
	n := 0
	next := func() string { n++; return "$" + strconv.Itoa(n) }
	return db.Replace(q, next, func(name string) string {
		switch name {
		case "in ids":
			return "= ANY(" + next() + "::bigint[])"
		case "rows ids":
			return "(SELECT unnest(" + next() + "::bigint[]) AS v)"
		case "in texts":
			return "= ANY(" + next() + "::text[])"
		case "hold":
			return "FOR SHARE"
		}
		return "{{" + name + "}}"
	})
}

func (dialect) List(v any) (any, error) { return v, nil }

func (dialect) Schema(ddl string) string {
	return strings.NewReplacer("{{id}}", "BIGINT PRIMARY KEY", "{{int}}", "BIGINT", "{{real}}", "DOUBLE PRECISION", "{{bytes}}", "BYTEA", "{{strict}}", "").Replace(ddl)
}

func (dialect) LockMigrations(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext('learn3 migrations'))")
	return err
}

func (dialect) Retry(err error) bool {
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (e.Code == "40001" || e.Code == "40P01")
}

func (dialect) Translate(err error) error {
	e, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return err
	}
	switch e.Code {
	case "23505":
		return errs.Wrap(errs.Conflict, err, "this exists already")
	case "23503":
		return errs.Wrap(errs.NotFound, err, "the thing that this belongs to does not exist")
	}
	return err
}

// Tell uses pg_notify. The commit does not wait for the disk, because nobody reads these texts after a crash.
func (dialect) Tell(ctx context.Context, d *sql.DB, list []db.Told) error {
	names, texts := make([]string, len(list)), make([]string, len(list))
	for i, t := range list {
		names[i], texts[i] = t.Name, t.Text
	}
	_, err := d.ExecContext(ctx, "SELECT set_config('synchronous_commit', 'off', true), (SELECT COUNT(pg_notify(name, text)) FROM unnest($1::text[], $2::text[]) AS t (name, text))", names, texts)
	return err
}

// Hear has its own connection, because one of the pool would be missing for the queries.
func (dialect) Hear(ctx context.Context, d *sql.DB, name string, ready func(), fn func(text string)) error {
	conn, err := d.Conn(ctx)
	if err != nil {
		return err
	}
	var cfg *pgx.ConnConfig
	err = errors.Join(conn.Raw(func(c any) error {
		cfg = c.(*stdlib.Conn).Conn().Config() // a copy
		return nil
	}), conn.Close())
	if err != nil {
		return err
	}
	cfg.OnNotification = nil // the one of the other connection
	pg, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = pg.Close(context.WithoutCancel(ctx)) }()
	if _, err := pg.Exec(ctx, "LISTEN "+pgx.Identifier{name}.Sanitize()); err != nil {
		return err
	}
	ready()
	for {
		n, err := pg.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		fn(n.Payload)
	}
}

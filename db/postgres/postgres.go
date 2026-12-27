// Package postgres registers the driver for Postgres 15 and later under the schemes "postgres" and "postgresql".
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // the driver "pgx"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
)

func init() {
	db.Register("postgres", driver{})
	db.Register("postgresql", driver{})
}

type driver struct{}

func (driver) Dialect() db.Dialect { return dialect{} }

func (driver) Open(ctx context.Context, addr string) (read, write *sql.DB, err error) {
	d, err := sql.Open("pgx", addr)
	if err != nil {
		return nil, nil, err
	}
	d.SetMaxOpenConns(20)
	d.SetMaxIdleConns(10)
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

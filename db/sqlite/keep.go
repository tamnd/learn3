package sqlite

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"

	"modernc.org/sqlite"
)

// maxKept is how many prepared statements a connection keeps. The features have fewer texts of queries than this, so only a program that puts values into its queries goes above it.
const maxKept = 500

// connector opens connections that keep their prepared statements. The preparation of a small query takes longer than the query, and the features ask the same ones again and again.
type connector struct{ driver.Connector }

func connect(dsn string) (driver.Connector, error) {
	c, err := sqlite.NewConnector(dsn)
	return connector{c}, err
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	x, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	in, ok := x.(inner)
	if !ok {
		return nil, errors.Join(errors.New("sqlite: the connection of the driver has too few methods"), x.Close())
	}
	return &conn{inner: in, kept: map[string]*statement{}}, nil
}

// inner has the methods of a connection that database/sql uses.
type inner interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.Pinger
	driver.QueryerContext
	driver.SessionResetter
	driver.Validator
}

// conn is used by one goroutine at a time, as each connection of database/sql.
type conn struct {
	inner
	kept map[string]*statement
}

type statement struct {
	driver.Stmt
	busy bool // its rows are open
}

// statement returns the prepared statement of a query, or nil when the query must run without one.
func (c *conn) statement(ctx context.Context, query string) (*statement, error) {
	if s := c.kept[query]; s != nil {
		if s.busy {
			return nil, nil // a loop over the rows of a query can ask the same query, and each needs its own statement
		}
		return s, nil
	}
	if !keeps(query) {
		return nil, nil
	}
	if len(c.kept) >= maxKept {
		if err := c.drop(); err != nil {
			return nil, err
		}
	}
	x, err := c.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	s := &statement{Stmt: x}
	c.kept[query] = s
	return s, nil
}

// keeps says whether a query can come again. The statements of a migration and the ones of the maintenance run one time.
func keeps(query string) bool {
	word, _, _ := strings.Cut(strings.TrimSpace(query), " ")
	switch strings.ToUpper(word) {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "WITH":
		return true
	}
	return false
}

// drop closes the statements that are not in use.
func (c *conn) drop() error {
	var all error
	for query, s := range c.kept {
		if !s.busy {
			all = errors.Join(all, s.Close())
			delete(c.kept, query)
		}
	}
	return all
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	s, err := c.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return c.inner.QueryContext(ctx, query, args)
	}
	r, err := s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	s.busy = true
	return &rows{r.(driver.RowsColumnScanner), s}, nil
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	s, err := c.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return c.inner.ExecContext(ctx, query, args)
	}
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

func (c *conn) Close() error {
	var all error
	for _, s := range c.kept {
		all = errors.Join(all, s.Close())
	}
	c.kept = nil
	return errors.Join(all, c.inner.Close())
}

// rows gives its statement back when it closes.
type rows struct {
	driver.RowsColumnScanner
	of *statement
}

func (r *rows) Close() error {
	err := r.RowsColumnScanner.Close()
	if r.of != nil {
		r.of.busy, r.of = false, nil
	}
	return err
}

package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// one opens a pool with one connection, so that the test can look at its statements.
func one(t *testing.T) *sql.DB {
	t.Helper()
	d, err := open(t.Context(), filepath.Join(t.TempDir(), "a.db"), "immediate", nil)
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	t.Cleanup(func() { d.Close() })
	run(t, d, "CREATE TABLE n (v INTEGER PRIMARY KEY) STRICT")
	run(t, d, "INSERT INTO n (v) VALUES (?), (?), (?)", 1, 2, 3)
	return d
}

func run(t *testing.T, d *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := d.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func kept(t *testing.T, d *sql.DB) (n int) {
	t.Helper()
	c, err := d.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Raw(func(x any) error { n = len(x.(*conn).kept); return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

func count(t *testing.T, d *sql.DB, query string, args ...any) (n int) {
	t.Helper()
	if err := d.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestStatementsAreKept(t *testing.T) {
	d := one(t)
	for i := range 5 {
		if n := count(t, d, "SELECT COUNT(*) FROM n WHERE v > ?", i); n != max(0, 3-i) {
			t.Errorf("%d numbers above %d", n, i)
		}
	}
	if n := kept(t, d); n != 2 {
		t.Errorf("%d statements, not the INSERT and the SELECT", n)
	}
	// A statement that failed works the next time.
	if _, err := d.ExecContext(t.Context(), "INSERT INTO n (v) VALUES (?), (?), (?)", 7, 8, 1); err == nil {
		t.Error("the same number two times")
	}
	run(t, d, "INSERT INTO n (v) VALUES (?), (?), (?)", 7, 8, 9)
	if n := count(t, d, "SELECT COUNT(*) FROM n WHERE v > ?", 0); n != 6 {
		t.Errorf("%d numbers", n)
	}
	// A new column changes what a kept statement returns.
	var v, w int
	all := func() error { return d.QueryRowContext(t.Context(), "SELECT * FROM n WHERE v = ?", 1).Scan(&v) }
	if err := all(); err != nil {
		t.Fatal(err)
	}
	run(t, d, "ALTER TABLE n ADD COLUMN w INTEGER NOT NULL DEFAULT 5")
	if err := all(); err == nil {
		t.Error("the kept statement does not show the new column")
	}
	if err := d.QueryRowContext(t.Context(), "SELECT * FROM n WHERE v = ?", 1).Scan(&v, &w); err != nil || w != 5 {
		t.Error(w, err)
	}
}

func TestTheSameQueryInALoop(t *testing.T) {
	d := one(t)
	tx, err := d.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Each level reads the numbers above the one of the level before it.
	var walk func(above int) int
	walk = func(above int) (n int) {
		list, err := tx.QueryContext(t.Context(), "SELECT v FROM n WHERE v > ? ORDER BY v", above)
		if err != nil {
			t.Fatal(err)
		}
		defer list.Close()
		for list.Next() {
			var v int
			if err := list.Scan(&v); err != nil {
				t.Fatal(err)
			}
			n += 1 + walk(v)
		}
		if err := list.Err(); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for range 3 {
		if n := walk(0); n != 7 {
			t.Errorf("%d numbers, not 7", n)
		}
	}
}

func TestAStoppedQueryGivesItsStatementBack(t *testing.T) {
	d := one(t)
	ctx, stop := context.WithCancel(t.Context())
	func() {
		list, err := d.QueryContext(ctx, "SELECT v FROM n ORDER BY v")
		if err != nil {
			t.Fatal(err)
		}
		defer list.Close()
		defer stop()
		if !list.Next() || list.Err() != nil {
			t.Error(list.Err())
		}
	}()
	if n := count(t, d, "SELECT v FROM n ORDER BY v"); n != 1 {
		t.Errorf("the first number is %d", n)
	}
	if n := kept(t, d); n != 2 {
		t.Errorf("%d statements", n)
	}
}

func TestTheNumberOfStatementsHasALimit(t *testing.T) {
	d := one(t)
	for i := range maxKept + 50 {
		if n := count(t, d, fmt.Sprintf("SELECT %d", i)); n != i {
			t.Fatal(n)
		}
	}
	if n := kept(t, d); n > maxKept {
		t.Errorf("%d statements", n)
	}
}

// BenchmarkQuery shows what the kept statements save.
func BenchmarkQuery(b *testing.B) {
	d, err := open(b.Context(), filepath.Join(b.TempDir(), "a.db"), "immediate", nil)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	if _, err := d.ExecContext(b.Context(), "CREATE TABLE n (v INTEGER PRIMARY KEY, w INTEGER NOT NULL) STRICT"); err != nil {
		b.Fatal(err)
	}
	if _, err := d.ExecContext(b.Context(), "INSERT INTO n (v, w) VALUES (1, 2)"); err != nil {
		b.Fatal(err)
	}
	ask := func(b *testing.B, query string) {
		for b.Loop() {
			var w int
			if err := d.QueryRowContext(b.Context(), query, 1).Scan(&w); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("kept", func(b *testing.B) { ask(b, "SELECT a.w FROM n a JOIN n b ON a.v = b.v WHERE a.v = ?") })
	b.Run("prepared each time", func(b *testing.B) { ask(b, "/**/ SELECT a.w FROM n a JOIN n b ON a.v = b.v WHERE a.v = ?") })
}

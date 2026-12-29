// Package dbtest runs a test on each database.
package dbtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	_ "github.com/tamnd/learn3/db/postgres" // for the tests on Postgres
	_ "github.com/tamnd/learn3/db/sqlite"   // for the tests on SQLite
)

// Env is the name of the variable with the address of a Postgres server for tests.
const Env = "LEARN3_TEST_POSTGRES"

// Each runs fn on a new SQLite database, and on a new Postgres schema when Env is set. It applies the migrations of the sets first. The test runs at the same time as the others of its package that use Each.
func Each(t *testing.T, fn func(t *testing.T, d *db.DB), sets ...db.Set) {
	t.Helper()
	t.Parallel()
	t.Run("sqlite", func(t *testing.T) {
		t.Parallel()
		fn(t, SQLite(t, sets...))
	})
	t.Run("postgres", func(t *testing.T) {
		t.Parallel() // before the database opens, so that a test that waits has no connections
		fn(t, Postgres(t, sets...))
	})
}

// SQLite returns a new database in a folder of the test.
func SQLite(t testing.TB, sets ...db.Set) *db.DB {
	t.Helper()
	return open(t, "sqlite:"+filepath.ToSlash(filepath.Join(t.TempDir(), "test.db")), sets)
}

// Postgres returns a new schema on the server of Env. The schema is deleted after the test. With no Env, the test is skipped.
func Postgres(t testing.TB, sets ...db.Set) *db.DB {
	t.Helper()
	return open(t, Address(t), sets)
}

// Address makes a new schema as Postgres does and returns its address, for a test that starts a server of its own.
func Address(t testing.TB) string {
	t.Helper()
	addr := os.Getenv(Env)
	if addr == "" {
		t.Skip("set " + Env + " to run this test on Postgres")
	}
	schema := "test_" + strings.ToLower(rand.Text()[:12])
	exec := func(ctx context.Context, q string) error {
		// The connection closes at once, because a server permits only some of them and many tests run at the same time.
		admin, err := db.Open(ctx, addr)
		if err != nil {
			return err
		}
		defer admin.Close()
		return admin.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec(q)
			return err
		})
	}
	if err := exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The context of the test has ended here.
		if err := exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("pool_max_conns", "5")
	u.RawQuery = q.Encode()
	return u.String()
}

func open(t testing.TB, addr string, sets []db.Set) *db.DB {
	t.Helper()
	d, err := db.Open(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	d.Strict()
	if _, err := d.Migrate(t.Context(), sets...); err != nil {
		t.Fatal(err)
	}
	return d
}

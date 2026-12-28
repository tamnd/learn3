package postgres

import (
	"strings"
	"testing"
)

func TestPool(t *testing.T) {
	for _, c := range []struct {
		in, out string
		size    int
	}{
		{"postgres://a:b%40c@localhost/learn3", "postgres://a:b%40c@localhost/learn3", poolSize},
		{"postgres://a@localhost/learn3?sslmode=disable&pool_max_conns=5", "postgres://a@localhost/learn3?sslmode=disable", 5},
		{"postgres://a@localhost/learn3?pool_max_conns=1", "postgres://a@localhost/learn3", 1},
	} {
		if out, size, err := pool(c.in); err != nil || out != c.out || size != c.size {
			t.Errorf("%s gives %s, %d, %v", c.in, out, size, err)
		}
	}
	for _, in := range []string{"postgres://a:secret@localhost/x?pool_max_conns=0", "postgres://a:secret@localhost/x?pool_max_conns=many", "postgres://a:secret@local host/%zz"} {
		if _, _, err := pool(in); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s gives the error %v", in, err)
		}
	}
}

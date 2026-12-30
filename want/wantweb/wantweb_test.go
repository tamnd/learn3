package wantweb_test

import (
	"testing"

	"github.com/tamnd/learn3/ui/uitest"
	"github.com/tamnd/learn3/want/wantweb"
)

func TestWords(t *testing.T) { uitest.Words(t, "pages", "..", "../wantapi") }

func TestReady(t *testing.T) {
	for _, c := range []struct {
		known, all int
		is, near   bool
	}{{0, 0, false, false}, {0, 3, false, false}, {5, 10, false, false}, {6, 10, false, true}, {89, 100, false, true}, {9, 10, true, false}, {3, 3, true, false}} {
		d := wantweb.Ready{Known: c.known, All: c.all}
		if d.Is() != c.is || d.Near() != c.near {
			t.Errorf("%d of %d: ready %v, near %v", c.known, c.all, d.Is(), d.Near())
		}
	}
}

package note

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	for _, c := range []struct{ name, base, a, b, want string }{
		{"nothing", "one\ntwo", "one\ntwo", "one\ntwo", "one\ntwo"},
		{"one side", "one\ntwo", "one\ntwo\nthree", "one\ntwo", "one\ntwo\nthree"},
		{"two places", "one\ntwo\nthree\nfour", "ONE\ntwo\nthree\nfour", "one\ntwo\nthree\nFOUR", "ONE\ntwo\nthree\nFOUR"},
		{"next to each other", "one\ntwo", "ONE\ntwo", "one\nTWO", "ONE\nTWO"},
		{"the same change", "one\ntwo", "one\n2", "one\n2", "one\n2"},
		{"a line less and a line more", "one\ntwo\nthree\nfour\nfive", "one\nthree\nfour\nfive", "one\ntwo\nthree\nfour\nnew\nfive", "one\nthree\nfour\nnew\nfive"},
		{"from nothing", "", "one", "", "one"},
		{"all lines gone", "one\ntwo\nthree", "", "one\ntwo\nthree", ""},
	} {
		if got, ok := Merge(c.base, c.a, c.b); !ok || got != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, got, ok, c.want)
		}
		if got, ok := Merge(c.base, c.b, c.a); !ok || got != c.want {
			t.Errorf("%s, the other way: %q, %v, want %q", c.name, got, ok, c.want)
		}
	}
	for _, c := range []struct{ name, base, a, b string }{
		{"the same line", "one\ntwo", "one\n2", "one\nzwei"},
		{"two lines at the end", "one", "one\nleft", "one\nright"},
		{"a change of a line that is gone", "one\ntwo\nthree", "one\nthree", "one\nTWO\nthree"},
	} {
		if got, ok := Merge(c.base, c.a, c.b); ok {
			t.Errorf("%s: %q, want no result", c.name, got)
		}
	}
}

// Random texts have many equal lines, which is hard for a method that looks for equal lines.
func TestMergeRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a test can guess its numbers
	text := func(n int) string {
		lines := make([]string, r.IntN(n))
		for i := range lines {
			lines[i] = string(rune('a' + r.IntN(4)))
		}
		return strings.Join(lines, "\n")
	}
	for range 5000 {
		base, a := text(20), text(20)
		for name, in := range map[string][3]string{"left": {base, a, base}, "right": {base, base, a}, "both": {base, a, a}} {
			if got, ok := Merge(in[0], in[1], in[2]); !ok || got != a {
				t.Fatalf("%s: base %q, a %q: %q, %v", name, base, a, got, ok)
			}
		}
		from, to := strings.Split(base, "\n"), strings.Split(a, "\n")
		var got []string
		at := 0
		for _, c := range changes(from, to) {
			got = append(append(got, from[at:c.from]...), c.lines...)
			at = c.to
		}
		if got = append(got, from[at:]...); !slices.Equal(got, to) {
			t.Fatalf("the changes from %q to %q give %q", from, to, got)
		}
		// Changes in two halves with a line between them never meet.
		c, d := text(20), text(20)
		if got, ok := Merge(base+"\n=\n"+a, c+"\n=\n"+a, base+"\n=\n"+d); !ok || got != c+"\n=\n"+d {
			t.Fatalf("base %q and %q, then %q and %q: %q, %v", base, a, c, d, got, ok)
		}
	}
}

func TestMergeLong(t *testing.T) {
	line := func(s string, n int) string { return strings.Repeat(s+"\n", n) }
	base, a := line("one", 20_000), line("two", 20_000)
	if got, ok := Merge(base, a, base); !ok || got != a {
		t.Error("a text with all lines new is lost")
	}
}

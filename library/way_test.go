package library

import (
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/library/pack"
)

// books makes an edition with two books. Each line is a concept with its section and what it needs.
func books(t *testing.T, lines ...string) *Edition {
	t.Helper()
	e := &Edition{Volumes: []pack.Volume{{Code: "A1"}, {Code: "B1"}}}
	for i := range e.Volumes {
		v := &e.Volumes[i]
		for _, c := range []string{"01", "02"} {
			ch := pack.Chapter{}
			for _, s := range []string{"01", "02", "03"} {
				ch.Sections = append(ch.Sections, pack.Section{Path: v.Code + "/" + c + "/" + s})
			}
			v.Chapters = append(v.Chapters, ch)
		}
	}
	var list []pack.Concept
	for _, line := range lines {
		f := strings.Fields(line)
		list = append(list, pack.Concept{ID: f[0], Home: strings.TrimPrefix(f[1], "-"), Needs: f[2:]})
	}
	if err := e.index(list); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestWay(t *testing.T) {
	e := books(t,
		"set A1/01/01",
		"map A1/01/02 set",
		"group B1/01/01 map",
		"order B1/01/02 group",
		"ring A1/01/03 group", // the book goes on, but it needs another book
		"field A1/02/01 ring",
		"word - set",
	)
	list := func(goals ...string) string {
		sections, alone := e.Way(e.Graph.Way(func(string) bool { return false }, goals...))
		return strings.Join(append(sections, alone...), " ")
	}
	if got, want := list("field", "order"), "A1/01/01 A1/01/02 B1/01/01 B1/01/02 A1/01/03 A1/02/01"; got != want {
		t.Errorf("the way is %s, want %s", got, want)
	}
	if got, want := list("word"), "A1/01/01 word"; got != want {
		t.Errorf("the way to a concept with no section is %s, want %s", got, want)
	}

	// Two sections that need each other: nothing is lost, and nothing is there two times.
	e = books(t, "a A1/01/01", "b A1/01/02 a", "c A1/01/01 b", "d A1/01/03 c")
	if got, want := list("d"), "A1/01/01 A1/01/02 A1/01/03"; got != want {
		t.Errorf("the way with a circle of sections is %s, want %s", got, want)
	}
}

func TestAsk(t *testing.T) {
	// A line of concepts: the best question is always in the middle.
	names := strings.Split("abcdefghijklmnop", "")
	lines := []string{"a A1/01/01"}
	for i, n := range names[1:] {
		lines = append(lines, n+" A1/01/01 "+names[i])
	}
	e := books(t, lines...)
	for knows := range len(names) + 1 {
		var can, cannot []string
		asked := 0
		for {
			q, open := e.Ask(names, func(id string) bool { return slices.Contains(can, id) }, func(id string) bool { return slices.Contains(cannot, id) })
			if q == "" {
				if open != 0 {
					t.Errorf("there is no question, but %d concepts are open", open)
				}
				break
			}
			if asked++; asked > 5 {
				t.Fatalf("more than 5 questions for 16 concepts in a line")
			}
			if slices.Index(names, q) < knows {
				can = append(can, q)
			} else {
				cannot = append(cannot, q)
			}
		}
		if last := len(can); knows > 0 && (last == 0 || slices.Max(can) != names[knows-1]) {
			t.Errorf("for a person who knows %d, the last answer yes is %v", knows, can)
		}
	}
}

func BenchmarkWay(b *testing.B) {
	// It is as large as the way to a goal at the end of all books.
	e := &Edition{}
	var concepts []pack.Concept
	var all []string
	for v := range 40 {
		x := pack.Volume{Code: "V" + string(rune('A'+v))}
		for c := range 10 {
			ch := pack.Chapter{}
			for s := range 6 {
				p := x.Code + "/" + string(rune('a'+c)) + "/" + string(rune('a'+s))
				ch.Sections = append(ch.Sections, pack.Section{Path: p})
				k := pack.Concept{ID: strings.ReplaceAll(p, "/", "-"), Home: p}
				for _, back := range []int{1, 7, 61, 300} {
					if n := len(all) - back; n >= 0 {
						k.Needs = append(k.Needs, all[n])
					}
				}
				concepts, all = append(concepts, k), append(all, k.ID)
			}
			x.Chapters = append(x.Chapters, ch)
		}
		e.Volumes = append(e.Volumes, x)
	}
	if err := e.index(concepts); err != nil {
		b.Fatal(err)
	}
	b.Run("way", func(b *testing.B) {
		for b.Loop() {
			e.Way(all)
		}
	})
	b.Run("ask", func(b *testing.B) {
		no := func(string) bool { return false }
		for b.Loop() {
			e.Ask(all, no, no)
		}
	})
}

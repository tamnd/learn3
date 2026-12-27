package graph

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// parse reads "a; b: a; c: a b".
func parse(s string) (nodes []Node) {
	for part := range strings.SplitSeq(s, ";") {
		id, needs, _ := strings.Cut(part, ":")
		nodes = append(nodes, Node{strings.TrimSpace(id), strings.Fields(needs)})
	}
	return nodes
}

const algebra = "rank: matrix dimension; set; map: set; field: set; vector: field; matrix: vector map; basis: vector; dimension: basis; group: set map"

func TestGraph(t *testing.T) {
	g, err := New(parse(algebra))
	if err != nil {
		t.Fatal(err)
	}
	knows := func(ids string) func(string) bool {
		list := strings.Fields(ids)
		return func(id string) bool { return slices.Contains(list, id) }
	}
	mixed := strings.Fields("nothing rank set basis")
	g.Sort(mixed)
	for _, c := range []struct {
		what string
		got  []string
		want string
	}{
		{"the needs of rank", g.Needs("rank"), "matrix dimension"},
		{"the needs of set", g.Needs("set"), ""},
		{"the needs of an unknown concept", g.Needs("nothing"), ""},
		{"what vector opens", g.Opens("vector"), "matrix basis"},
		{"all needs of matrix", g.AllNeeds("matrix"), "set map field vector"},
		{"all needs of matrix and vector", g.AllNeeds("matrix", "vector", "nothing"), "set map field vector"},
		{"all that vector opens", g.AllOpens("vector"), "matrix basis dimension rank"},
		{"the way to rank", g.Way(knows(""), "rank"), "set map field vector matrix basis dimension rank"},
		{"the way to rank from vector", g.Way(knows("vector map"), "rank"), "matrix basis dimension rank"},
		{"the way to two goals", g.Way(knows("vector map"), "dimension", "basis"), "basis dimension"},
		{"the way to a known goal", g.Way(knows("vector"), "vector"), ""},
		{"ready at the start", g.Ready(knows("")), "set"},
		{"ready after vector", g.Ready(knows("set field vector")), "map basis"},
		{"the sorted list", mixed, "set basis rank nothing"},
	} {
		if got := strings.Join(c.got, " "); got != c.want {
			t.Errorf("%s: got %q, want %q", c.what, got, c.want)
		}
	}
	if g.Len() != 9 || !g.Has("rank") || g.Has("nothing") {
		t.Error("the graph has the wrong concepts")
	}
	if g.Level("set") != 0 || g.Level("rank") != 5 || g.Level("nothing") != 0 {
		t.Errorf("the level of rank is %d", g.Level("rank"))
	}
}

func TestMistakes(t *testing.T) {
	for in, want := range map[string]string{
		"a; b: a; a":                    `"a" is there two times`,
		"a: b":                          `a needs "b", which is no concept`,
		"a: a":                          "need each other: a, a",
		"x; a: x b; b: c x; c: a; d: a": "need each other: a, b, c, a",
		"d: a; a: b; b: a":              "need each other: a, b, a",
	} {
		if _, err := New(parse(in)); err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", in, err, want)
		}
	}
	_, err := New(parse("a: b; b: a"))
	if c, ok := errors.AsType[Circle](err); !ok || len(c) != 3 {
		t.Errorf("the error is %#v", err)
	}
}

// random makes a graph with as many concepts and edges as mathematics has. The numbers go down, so the order of the nodes is never the order for learning.
func random(n int) []Node {
	r := rand.New(rand.NewPCG(1, 2))
	nodes := make([]Node, n)
	for i := range nodes {
		nodes[i].ID = fmt.Sprint("c", i)
		for range min(n-1-i, r.IntN(5)) {
			nodes[i].Needs = append(nodes[i].Needs, fmt.Sprint("c", i+1+r.IntN(n-1-i)))
		}
	}
	return nodes
}

func TestLargeGraph(t *testing.T) {
	nodes := random(2000)
	g, err := New(nodes)
	if err != nil {
		t.Fatal(err)
	}
	needs := map[string][]string{}
	for _, n := range nodes {
		needs[n.ID] = n.Needs
	}
	// A slow and simple way to the same answers.
	var before func(id string, seen map[string]bool)
	before = func(id string, seen map[string]bool) {
		for _, n := range needs[id] {
			if !seen[n] {
				seen[n] = true
				before(n, seen)
			}
		}
	}
	for i := 0; i < len(nodes); i += 97 {
		id, seen := nodes[i].ID, map[string]bool{}
		before(id, seen)
		all := g.AllNeeds(id)
		if len(all) != len(seen) {
			t.Fatalf("%s needs %d concepts, and the graph gives %d", id, len(seen), len(all))
		}
		done := map[string]bool{}
		for _, a := range all {
			if !seen[a] {
				t.Fatalf("%s does not need %s", id, a)
			}
			for _, n := range needs[a] {
				if !done[n] {
					t.Fatalf("%s comes before %s", a, n)
				}
			}
			done[a] = true
			if !slices.Contains(g.AllOpens(a), id) {
				t.Fatalf("%s does not open %s", a, id)
			}
		}
	}
}

func BenchmarkNew(b *testing.B) {
	nodes := random(10_000)
	for b.Loop() {
		if _, err := New(nodes); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWay(b *testing.B) {
	g, err := New(random(10_000))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		g.Way(func(string) bool { return false }, "c0")
	}
}

func BenchmarkReady(b *testing.B) {
	g, err := New(random(10_000))
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		g.Ready(func(id string) bool { return id > "c5" })
	}
}

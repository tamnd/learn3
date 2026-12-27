// Package graph has the order of concepts: what each one needs, and what it opens. It works in memory and knows nothing about texts, so a program can use it by itself.
package graph

import (
	"container/heap"
	"fmt"
	"slices"
	"strings"
)

// Node is a concept with the ones that come directly before it.
type Node struct {
	ID    string
	Needs []string
}

// Graph is a set of concepts. It does not change, so many goroutines can use it at the same time. An id that is not in the graph has no neighbours.
type Graph struct {
	ids   []string // in an order that has each concept after all that it needs
	at    map[string]int32
	needs edges
	opens edges
	level []int32
}

// edges has the neighbours of the concept i in to[from[i]:from[i+1]].
type edges struct{ from, to []int32 }

func (e edges) of(i int32) []int32 { return e.to[e.from[i]:e.from[i+1]] }

// Circle is the error for concepts that need each other. The last one is the first one again.
type Circle []string

func (c Circle) Error() string { return "these concepts need each other: " + strings.Join(c, ", ") }

// New makes a graph. When the needs leave a choice, the order of the nodes stays, so give them in the order of a book. The error is a Circle, or it names an id that is not there or is there two times.
func New(nodes []Node) (*Graph, error) {
	given := make(map[string]int32, len(nodes))
	for i, n := range nodes {
		if _, two := given[n.ID]; two {
			return nil, fmt.Errorf("the concept %q is there two times", n.ID)
		}
		given[n.ID] = int32(i)
	}
	needs, opens, open := make([][]int32, len(nodes)), make([][]int32, len(nodes)), make([]int, len(nodes))
	for i, n := range nodes {
		for _, id := range n.Needs {
			to, ok := given[id]
			if !ok {
				return nil, fmt.Errorf("%s needs %q, which is no concept", n.ID, id)
			}
			if slices.Contains(needs[i], to) {
				continue
			}
			needs[i], opens[to] = append(needs[i], to), append(opens[to], int32(i))
			open[i]++
		}
	}

	// Take the first concept that has everything before it, again and again.
	var ready numbers
	for i := range nodes {
		if open[i] == 0 {
			ready = append(ready, int32(i)) // the numbers go up, so this is a heap
		}
	}
	order, place := make([]int32, 0, len(nodes)), make([]int32, len(nodes))
	for len(ready) > 0 {
		i := heap.Pop(&ready).(int32)
		place[i] = int32(len(order))
		order = append(order, i)
		for _, j := range opens[i] {
			if open[j]--; open[j] == 0 {
				heap.Push(&ready, j)
			}
		}
	}
	if len(order) < len(nodes) {
		return nil, circle(nodes, needs, open)
	}

	g := &Graph{ids: make([]string, len(nodes)), at: given, level: make([]int32, len(nodes))}
	for k, i := range order {
		g.ids[k] = nodes[i].ID
		g.at[nodes[i].ID] = int32(k)
	}
	g.needs, g.opens = pack(order, place, needs), pack(order, place, opens)
	for k := range g.ids {
		for _, n := range g.needs.of(int32(k)) {
			g.level[k] = max(g.level[k], g.level[n]+1)
		}
	}
	return g, nil
}

// pack writes the edges with the numbers of the new order.
func pack(order, place []int32, list [][]int32) edges {
	e := edges{from: make([]int32, 1, len(order)+1)}
	for _, i := range order {
		start := len(e.to)
		for _, j := range list[i] {
			e.to = append(e.to, place[j])
		}
		slices.Sort(e.to[start:])
		e.from = append(e.from, int32(len(e.to)))
	}
	return e
}

// circle finds a circle. Each concept that is still open needs another one that is open, so a walk along them comes back to a place where it was.
func circle(nodes []Node, needs [][]int32, open []int) Circle {
	i := int32(slices.IndexFunc(open, func(n int) bool { return n > 0 }))
	var way []int32
	for !slices.Contains(way, i) {
		way = append(way, i)
		i = needs[i][slices.IndexFunc(needs[i], func(n int32) bool { return open[n] > 0 })]
	}
	var c Circle
	for _, j := range append(way[slices.Index(way, i):], i) {
		c = append(c, nodes[j].ID)
	}
	return c
}

// numbers is a heap with the smallest number first.
type numbers []int32

func (n numbers) Len() int           { return len(n) }
func (n numbers) Less(i, j int) bool { return n[i] < n[j] }
func (n numbers) Swap(i, j int)      { n[i], n[j] = n[j], n[i] }
func (n *numbers) Push(x any)        { *n = append(*n, x.(int32)) }
func (n *numbers) Pop() any {
	last := len(*n) - 1
	x := (*n)[last]
	*n = (*n)[:last]
	return x
}

// Len returns the number of concepts.
func (g *Graph) Len() int { return len(g.ids) }

// Has says whether a concept is in the graph.
func (g *Graph) Has(id string) bool {
	_, ok := g.at[id]
	return ok
}

// Level returns 0 for a concept that needs nothing, and otherwise one more than the highest level of what it needs. It is the length of the longest way to the concept.
func (g *Graph) Level(id string) int {
	if i, ok := g.at[id]; ok {
		return int(g.level[i])
	}
	return 0
}

// Needs returns the concepts that come directly before a concept.
func (g *Graph) Needs(id string) []string { return g.next(g.needs, id) }

// Opens returns the concepts that come directly after a concept.
func (g *Graph) Opens(id string) []string { return g.next(g.opens, id) }

func (g *Graph) next(e edges, id string) []string {
	i, ok := g.at[id]
	if !ok {
		return nil
	}
	return g.names(e.of(i))
}

func (g *Graph) names(list []int32) []string {
	names := make([]string, len(list))
	for k, i := range list {
		names[k] = g.ids[i]
	}
	return names
}

// AllNeeds returns everything that comes before some concepts, directly or not, in an order for learning. The concepts themselves are not in the result, except when one of them needs another.
func (g *Graph) AllNeeds(ids ...string) []string { return g.names(g.all(g.needs, ids, nil)) }

// AllOpens returns everything that comes after some concepts, directly or not, in an order for learning.
func (g *Graph) AllOpens(ids ...string) []string { return g.names(g.all(g.opens, ids, nil)) }

// all walks from some concepts along the edges, and stops at the concepts that skip names.
func (g *Graph) all(e edges, ids []string, skip func(string) bool) (found []int32) {
	seen := make([]bool, len(g.ids))
	var work []int32
	for _, id := range ids {
		if i, ok := g.at[id]; ok {
			work = append(work, i)
		}
	}
	for len(work) > 0 {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		for _, j := range e.of(i) {
			if !seen[j] {
				seen[j] = true
				if skip == nil || !skip(g.ids[j]) {
					found, work = append(found, j), append(work, j)
				}
			}
		}
	}
	slices.Sort(found)
	return found
}

// Way returns what a person has to learn for a goal, with the goal at the end, in an order that has each concept after all that it needs. It does not look behind a concept that the person knows.
func (g *Graph) Way(known func(id string) bool, goals ...string) []string {
	goals = slices.DeleteFunc(slices.Clone(goals), known)
	list := g.all(g.needs, goals, known)
	for _, id := range goals {
		if i, ok := g.at[id]; ok {
			list = append(list, i)
		}
	}
	slices.Sort(list)
	return g.names(slices.Compact(list))
}

// Ready returns the concepts that a person does not know, but knows everything directly before them.
func (g *Graph) Ready(known func(id string) bool) (list []string) {
	knows := make([]bool, len(g.ids))
	for i, id := range g.ids {
		knows[i] = known(id)
	}
	for i, id := range g.ids {
		if !knows[i] && !slices.ContainsFunc(g.needs.of(int32(i)), func(n int32) bool { return !knows[n] }) {
			list = append(list, id)
		}
	}
	return list
}

// Sort puts concepts into an order for learning. An id that is not in the graph comes at the end.
func (g *Graph) Sort(ids []string) {
	place := func(id string) int32 {
		if i, ok := g.at[id]; ok {
			return i
		}
		return int32(len(g.ids))
	}
	slices.SortStableFunc(ids, func(a, b string) int { return int(place(a) - place(b)) })
}

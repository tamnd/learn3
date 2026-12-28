package library

import (
	"slices"

	"github.com/tamnd/learn3/library/pack"
)

// Way returns the sections that a person reads to learn some concepts, by their paths, in an order for learning. The concepts are all that the person has to learn, as the graph gives them, and concepts that no section defines are in the second result.
//
// A section comes after the sections that define what it needs. When that leaves a choice, the way stays in the chapter, and then in the book, so that a reader does not jump between books more often than necessary. Two sections can need each other through different concepts. Then the first one in the order of the books comes first.
func (e *Edition) Way(concepts []string) (sections, alone []string) {
	in := map[string]bool{}
	var list []Place
	for _, id := range concepts {
		c := e.concepts[id]
		if c == nil {
			continue
		}
		p, ok := e.sections[c.Home]
		switch {
		case !ok:
			alone = append(alone, id)
		case !in[c.Home]:
			in[c.Home] = true
			list = append(list, p)
		}
	}
	wanted := map[string]bool{}
	for _, id := range concepts {
		wanted[id] = true
	}
	// waits has the number of sections that must come before each section, and opens has the sections that wait for it.
	waits, opens := map[string]int{}, map[string][]string{}
	for _, p := range list {
		here, before := p.Section.Path, map[string]bool{}
		for _, id := range e.defines[here] {
			if !wanted[id] {
				continue
			}
			for _, need := range e.Graph.Needs(id) {
				if home := e.concepts[need].Home; wanted[need] && in[home] && home != here && !before[home] {
					before[home] = true
					opens[home] = append(opens[home], here)
				}
			}
		}
		waits[here] = len(before)
	}
	slices.SortFunc(list, func(a, b Place) int { return a.at - b.at })

	var last Place
	for len(list) > 0 {
		best, points := 0, -1
		for i, p := range list {
			n := 0
			if waits[p.Section.Path] == 0 {
				n = 4
				if last.Section != nil && p.Volume == last.Volume {
					n++
					if p.Chapter == last.Chapter {
						n++
					}
				}
			}
			if n > points {
				best, points = i, n
			}
		}
		last = list[best]
		list = slices.Delete(list, best, best+1)
		path := last.Section.Path
		sections = append(sections, path)
		for _, x := range opens[path] {
			waits[x]--
		}
	}
	return sections, alone
}

// Sections returns all sections of a volume, in their order.
func Sections(v *pack.Volume) (list []*pack.Section) {
	for i := range v.Chapters {
		for j := range v.Chapters[i].Sections {
			list = append(list, &v.Chapters[i].Sections[j])
		}
	}
	return list
}

// Ask finds the best next question for a person who wants to learn some concepts: do you know this one? It is the concept that says most about the others, because who knows a concept knows what it needs, and who does not know it does not know what comes after it. The second result is the number of concepts that are still open. The result is empty when nothing is open.
//
// All is what the goals need, with the goals. Can says that the person knows a concept, and cannot that they do not know it.
func (e *Edition) Ask(all []string, can, cannot func(id string) bool) (concept string, open int) {
	in := make(map[string]int, len(all))
	for i, id := range all {
		in[id] = i
	}
	const (
		unknown = iota
		yes
		no
	)
	state := make([]byte, len(all))
	needs, opens := make([][]int, len(all)), make([][]int, len(all))
	for i, id := range all {
		for _, n := range e.Graph.Needs(id) {
			if j, ok := in[n]; ok {
				needs[i], opens[j] = append(needs[i], j), append(opens[j], i)
			}
		}
	}
	mark := make([]int, len(all))
	round := 0
	var stack []int
	// walk goes from a concept to all the ones that lead on from it and that are open, and returns their number with the concept itself.
	walk := func(from int, next [][]int, do func(i int)) (n int) {
		round++
		stack = append(stack[:0], from)
		mark[from] = round
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n++
			if do != nil {
				do(i)
			}
			for _, j := range next[i] {
				if mark[j] != round && state[j] == unknown {
					mark[j] = round
					stack = append(stack, j)
				}
			}
		}
		return n
	}
	for i, id := range all {
		if state[i] == unknown && can(id) {
			walk(i, needs, func(k int) { state[k] = yes })
		}
	}
	for i, id := range all {
		if state[i] != yes && cannot(id) {
			walk(i, opens, func(k int) { state[k] = no })
		}
	}
	best := 0
	for i := range all {
		if state[i] != unknown {
			continue
		}
		open++
		if n := min(walk(i, needs, nil), walk(i, opens, nil)); n > best {
			best, concept = n, all[i]
		}
	}
	return concept, open
}

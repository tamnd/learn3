package note

import (
	"slices"
	"strings"
)

// change puts lines in place of the lines from "from" to "to" of another text.
type change struct {
	from, to int
	lines    []string
}

// Merge joins two texts that both started as base. It works with whole lines. The result is false when both changed the same place in different ways.
func Merge(base, a, b string) (string, bool) {
	old := strings.Split(base, "\n")
	left, right := changes(old, strings.Split(a, "\n")), changes(old, strings.Split(b, "\n"))
	var out []string
	at := 0
	take := func(c change) {
		out = append(append(out, old[at:c.from]...), c.lines...)
		at = c.to
	}
	for len(left) > 0 || len(right) > 0 {
		switch {
		case len(right) == 0 || len(left) > 0 && before(left[0], right[0]):
			take(left[0])
			left = left[1:]
		case len(left) == 0 || before(right[0], left[0]):
			take(right[0])
			right = right[1:]
		case left[0].from == right[0].from && left[0].to == right[0].to && slices.Equal(left[0].lines, right[0].lines):
			take(left[0])
			left, right = left[1:], right[1:]
		default:
			return "", false
		}
	}
	return strings.Join(append(out, old[at:]...), "\n"), true
}

// before says that a ends where b starts, or earlier. When one of them only adds lines at that place, their order is not known.
func before(a, b change) bool {
	return a.to < b.from || a.to == b.from && a.from < a.to && b.from < b.to
}

// changes returns the changes that make the second text out of the first one, in the order of the text.
func changes(from, to []string) []change {
	start := 0
	for start < min(len(from), len(to)) && from[start] == to[start] {
		start++
	}
	i, j := len(from), len(to)
	for i > start && j > start && from[i-1] == to[j-1] {
		i--
		j--
	}
	from, to = from[start:i], to[start:j]
	var out []change
	i, j = 0, 0
	for _, p := range append(common(from, to), pair{len(from), len(to)}) {
		if i < p.a || j < p.b {
			out = append(out, change{start + i, start + p.a, to[j:p.b]})
		}
		i, j = p.a+1, p.b+1
	}
	return out
}

// pair is a line that two texts have in common.
type pair struct{ a, b int }

// maxSteps is the largest number of different lines that common looks for. Above it, the whole middle of the text is one change.
const maxSteps = 1000

// common finds the longest list of lines that two texts have in the same order. It is the method of Myers, "An O(ND) Difference Algorithm and Its Variations", 1986.
func common(a, b []string) []pair {
	limit := min(len(a)+len(b), maxSteps)
	zero := limit + 1
	far := make([]int, 2*limit+3) // far[zero+k] is the last line of a that a way on the diagonal k reaches
	var ways [][]int              // what far was before each step, only the part that the step reads
	for d := 0; d <= limit; d++ {
		ways = append(ways, slices.Clone(far[zero-d-1:zero+d+2]))
		for k := -d; k <= d; k += 2 {
			x := far[zero+k+1]
			if !down(far, zero, k, d) {
				x = far[zero+k-1] + 1
			}
			for x < len(a) && x-k < len(b) && a[x] == b[x-k] {
				x++
			}
			far[zero+k] = x
			if x == len(a) && x-k == len(b) {
				return back(ways, x, len(b))
			}
		}
	}
	return nil
}

// down says that step d comes to the diagonal k by a line of b, and not by a line of a.
func down(far []int, zero, k, d int) bool {
	return k == -d || k != d && far[zero+k-1] < far[zero+k+1]
}

// back goes from the end of both texts to the start, and collects the equal lines.
func back(ways [][]int, x, y int) []pair {
	var out []pair
	for d := len(ways) - 1; d >= 0; d-- {
		way, zero, k := ways[d], d+1, x-y
		px, py := 0, 0
		if d > 0 {
			from := k - 1
			if down(way, zero, k, d) {
				from = k + 1
			}
			px = way[zero+from]
			py = px - from
		}
		for x > px && y > py {
			x--
			y--
			out = append(out, pair{x, y})
		}
		x, y = px, py
	}
	slices.Reverse(out)
	return out
}

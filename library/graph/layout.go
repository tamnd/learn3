package graph

import (
	"cmp"
	"maps"
	"math"
	"slices"
)

// Box is a concept on a picture. The caller gives the width, and Lay finds the place of the middle of the box.
type Box struct {
	Width float64
	Early bool // it comes from outside the picture, so it stands directly above the first box that needs it
	X, Y  float64

	layer int
}

// Space has the sizes of a picture.
type Space struct {
	Width  float64 // of the picture
	Row    float64 // the height of a box
	Beside float64 // between two boxes in a row
	Below  float64 // between two rows with no lines between them
	Line   float64 // between two rows with lines between them
}

// Lay finds a place for each box, and returns the height of the picture. A line goes from a box to one that needs it, by their numbers, and always leads down. The lines must not have a circle. A layer that is wider than the picture takes more than one row, so the picture never gets wider. For Ways, a box must leave the space Beside on its two sides.
func Lay(s Space, boxes []Box, lines [][2]int) (height float64) {
	up, down := make([][]int, len(boxes)), make([][]int, len(boxes))
	for _, l := range lines {
		down[l[0]], up[l[1]] = append(down[l[0]], l[1]), append(up[l[1]], l[0])
	}
	layers := inLayers(boxes, up, down)

	// The boxes start in the order of the caller. Then each layer follows the boxes above it, and then the ones below it, a few times. This takes away most of the crossings.
	rows := make([][][]int, len(layers))
	for i, layer := range layers {
		rows[i] = s.rows(boxes, layer)
	}
	for turn := range 8 {
		near := up
		if turn%2 == 1 {
			near = down
		}
		for n := range layers {
			i := n
			if turn%2 == 1 {
				i = len(layers) - 1 - n
			}
			at := map[int]float64{}
			for _, b := range layers[i] {
				at[b] = middle(boxes, near[b], boxes[b].X)
			}
			slices.SortStableFunc(layers[i], func(a, b int) int {
				switch {
				case at[a] < at[b]:
					return -1
				case at[a] > at[b]:
					return 1
				}
				return 0
			})
			rows[i] = s.rows(boxes, layers[i])
		}
	}

	for i, layer := range rows {
		if i > 0 {
			height += s.Line
		}
		for j, row := range layer {
			if j > 0 {
				height += s.Below
			}
			for _, b := range row {
				boxes[b].Y = height + s.Row/2
			}
			height += s.Row
		}
	}
	return height
}

// inLayers puts each box one layer below the lowest one that it needs. An early box goes directly above the first box that needs it.
func inLayers(boxes []Box, up, down [][]int) (layers [][]int) {
	done := make([]bool, len(boxes))
	var find func(b int) int
	find = func(b int) int {
		if !done[b] {
			done[b] = true
			boxes[b].layer = 0
			for _, a := range up[b] {
				if boxes[a].Early {
					boxes[b].layer = max(boxes[b].layer, 1)
				} else {
					boxes[b].layer = max(boxes[b].layer, find(a)+1)
				}
			}
		}
		return boxes[b].layer
	}
	last := 0
	for b := range boxes {
		if !boxes[b].Early {
			last = max(last, find(b))
		}
	}
	for b := range boxes {
		if boxes[b].Early {
			first := 1
			for i, a := range down[b] {
				if i == 0 || boxes[a].layer < first {
					first = boxes[a].layer
				}
			}
			boxes[b].layer = max(first-1, 0)
		}
	}
	layers = make([][]int, last+1)
	for b := range boxes {
		layers[boxes[b].layer] = append(layers[boxes[b].layer], b)
	}
	return slices.DeleteFunc(layers, func(l []int) bool { return len(l) == 0 })
}

// rows puts the boxes of a layer into as few rows as possible, each one in the middle of the picture. Neighbours go to different rows, so a box stays close to its place from left to right.
func (s Space) rows(boxes []Box, layer []int) [][]int {
	for n := 1; ; n++ {
		rows, wide := make([][]int, n), make([]float64, n)
		for i, b := range layer {
			if len(rows[i%n]) > 0 {
				wide[i%n] += s.Beside
			}
			rows[i%n] = append(rows[i%n], b)
			wide[i%n] += boxes[b].Width
		}
		if n < len(layer) && slices.Max(wide) > s.Width {
			continue
		}
		for i, row := range rows {
			x := (s.Width - wide[i]) / 2
			for _, b := range row {
				boxes[b].X = x + boxes[b].Width/2
				x += boxes[b].Width + s.Beside
			}
		}
		return rows
	}
}

// middle returns the middle of some boxes from left to right, or a place when there is no box.
func middle(boxes []Box, list []int, or float64) float64 {
	if len(list) == 0 {
		return or
	}
	sum := 0.0
	for _, b := range list {
		sum += boxes[b].X
	}
	return math.Round(sum / float64(len(list)))
}

// Ways returns the points of each line after Lay. A line goes from the bottom of a box to the top of another one, and it goes straight down through a gap in each row between them, so it is never behind a box. The points come in pairs: from the first to the second the line moves to its next gap, from the second to the third it goes straight down, and so on.
func Ways(s Space, boxes []Box, lines [][2]int) [][][2]float64 {
	rows := map[float64][]Box{}
	for _, b := range boxes {
		rows[b.Y] = append(rows[b.Y], b)
	}
	heights := slices.Sorted(maps.Keys(rows))
	for _, row := range rows {
		slices.SortFunc(row, func(a, b Box) int { return cmp.Compare(a.X, b.X) })
	}
	ways := make([][][2]float64, len(lines))
	for i, l := range lines {
		from, to := boxes[l[0]], boxes[l[1]]
		// The way with the smallest moves to the side wins. A move costs its square, so two small moves are better than a large one.
		type step struct{ x, cost, y float64 }
		steps, before := [][]step{{{x: from.X, y: from.Y}}}, [][]int{{0}}
		next := func(y float64, places []float64) {
			last := steps[len(steps)-1]
			list, back := make([]step, len(places)), make([]int, len(places))
			for j, x := range places {
				list[j] = step{x, math.Inf(1), y}
				for k, p := range last {
					if cost := p.cost + (x-p.x)*(x-p.x)/(y-p.y-s.Row); cost < list[j].cost {
						list[j].cost, back[j] = cost, k
					}
				}
			}
			steps, before = append(steps, list), append(before, back)
		}
		for _, y := range heights {
			if y > from.Y && y < to.Y {
				next(y, s.gaps(rows[y], from.X, to.X))
			}
		}
		next(to.Y, []float64{to.X})

		way := make([][2]float64, 2*len(steps)-2)
		for j, k := len(steps)-1, 0; j >= 0; j-- {
			at := steps[j][k]
			if j > 0 {
				way[2*j-1] = [2]float64{at.x, at.y - s.Row/2}
			}
			if j < len(steps)-1 {
				way[2*j] = [2]float64{at.x, at.y + s.Row/2}
			}
			k = before[j][k]
		}
		ways[i] = way
	}
	return ways
}

// gaps returns the places where a line can go through a row: between two boxes, and beside the row, as close as possible to the ends of the line.
func (s Space) gaps(row []Box, ends ...float64) (list []float64) {
	for i, b := range row[1:] {
		list = append(list, (row[i].X+row[i].Width/2+b.X-b.Width/2)/2)
	}
	first, last := row[0], row[len(row)-1]
	left, right := first.X-(first.Width+s.Beside)/2, last.X+(last.Width+s.Beside)/2
	for _, x := range ends {
		if left >= 0 {
			list = append(list, max(min(x, left), 0))
		}
		if right <= s.Width {
			list = append(list, min(max(x, right), s.Width))
		}
	}
	return list
}

// Direct returns the lines without the ones that say nothing new: when there is a way from a to c over other boxes, the line from a to c is not in the result. The lines must not have a circle.
func Direct(lines [][2]int) [][2]int {
	down := map[int][]int{}
	for _, l := range lines {
		down[l[0]] = append(down[l[0]], l[1])
	}
	below := map[int]map[int]bool{} // everything below a box
	var find func(a int) map[int]bool
	find = func(a int) map[int]bool {
		if all, ok := below[a]; ok {
			return all
		}
		all := map[int]bool{}
		for _, b := range down[a] {
			all[b] = true
			maps.Copy(all, find(b))
		}
		below[a] = all
		return all
	}
	return slices.DeleteFunc(slices.Clone(lines), func(l [2]int) bool {
		return slices.ContainsFunc(down[l[0]], func(b int) bool { return b != l[1] && find(b)[l[1]] })
	})
}

package cover

import "math"

// Point is a place in a figure. A figure uses the part from 8 to 142 to the right, and the part from 60 to 192 down.
type Point struct{ X, Y float64 }

// Canvas takes a figure as lines and areas. So another package can draw it in its own way, as poster does.
type Canvas interface {
	// Line draws lines with round ends. A line of one point is a dot. The number seen is the opacity, and the parts of one call have it together, so they do not add up where they cross.
	Line(seen, thick float64, lines [][]Point)

	// Fill draws areas.
	Fill(seen float64, areas [][]Point)
}

// Draw sends the figure of a look to a canvas. It is false for a subject or a figure that does not exist.
func (l Look) Draw(on Canvas) bool { return l.draw(flat{on}) }

// flat makes lines and areas from the parts of a figure.
type flat struct{ to Canvas }

func points(list []point) []Point {
	out := make([]Point, len(list))
	for i, p := range list {
		out[i] = Point{p.x, p.y}
	}
	return out
}

func (f flat) strokes(seen, thick float64, lines ...[]point) {
	out := make([][]Point, len(lines))
	for i, l := range lines {
		out[i] = points(l)
	}
	f.to.Line(seen, thick, out)
}

func (f flat) shape(seen float64, area ...point) { f.to.Fill(seen, [][]Point{points(area)}) }

func (f flat) dots(seen, r float64, list ...point) {
	out := make([][]Point, len(list))
	for i, p := range list {
		out[i] = []Point{{p.x, p.y}}
	}
	f.to.Line(seen, 2*r, out)
}

func (f flat) circle(fill, line, x, y, r float64) {
	round := Box(x-r, y-r, 2*r, 2*r, r)
	if fill > 0 {
		f.to.Fill(fill, [][]Point{round})
	}
	if line > 0 {
		f.to.Line(line, 2.2, [][]Point{append(round, round[0])})
	}
}

func (f flat) box(seen, x, y, w, h, round float64) {
	f.to.Fill(seen, [][]Point{Box(x, y, w, h, round)})
}

func (f flat) tiles(seen float64, middles []point) {
	out := make([][]Point, len(middles))
	for i, m := range middles {
		out[i] = Box(m.x-4.8, m.y-4.8, 9.6, 9.6, 1.5)
	}
	f.to.Fill(seen, out)
}

// Box returns the line around a rectangle with round corners.
func Box(x, y, w, h, round float64) []Point {
	round = max(0, min(round, w/2, h/2))
	if round == 0 {
		return []Point{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	}
	const steps = 12
	var out []Point
	for i, c := range []Point{{x + w - round, y + round}, {x + w - round, y + h - round}, {x + round, y + h - round}, {x + round, y + round}} {
		for k := range steps + 1 {
			sin, cos := math.Sincos(math.Pi / 2 * (float64(i) + float64(k)/steps))
			out = append(out, Point{c.X + round*sin, c.Y - round*cos})
		}
	}
	return out
}

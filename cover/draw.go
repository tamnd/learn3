package cover

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
)

// The size of a cover. The name of the work stands above top, so a figure uses the part below it.
const (
	width, height = 150.0, 200.0
	midX, midY    = 75.0, 128.0
)

// SVG returns the picture, at most 6 KB. It is nil for a subject or a figure that does not exist.
func (l Look) SVG() []byte {
	var b svg
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 150 200"><path fill="%s" d="M0 0h150v200H0z"/><g fill="none" stroke="%s" stroke-linecap="round" stroke-linejoin="round" color="%[2]s">`, Colours[l.Subject], l.Ink())
	if !l.draw(&b) {
		return nil
	}
	b.WriteString("</g></svg>")
	return b.Bytes()
}

// Ink is the colour of the lines and the letters on the cover.
func (l Look) Ink() string {
	if l.Dark() {
		return "#121416"
	}
	return "#ffffff"
}

// draw sends the figure to a canvas. It is false for a look that does not exist.
func (l Look) draw(on canvas) bool {
	f := draw[l.Figure]
	if Colours[l.Subject] == "" || f == nil || l.Seed < 0 || l.Seed > 999 {
		return false
	}
	f(&pen{on, rand.New(rand.NewPCG(uint64(l.Seed), 3))}) //nolint:gosec // a cover has no secret
	return true
}

type point struct{ x, y float64 }

// pen draws a figure. Its numbers come from the seed of the look.
type pen struct {
	canvas
	*rand.Rand
}

// between returns a number from a to b.
func (p *pen) between(a, b float64) float64 { return a + (b-a)*p.Float64() }

// line draws a line through points. Several lines with one look are smaller as one path, which strokes does.
func (p *pen) line(seen, thick float64, points ...point) { p.strokes(seen, thick, points) }

// canvas takes the parts of a figure. The number seen is the opacity of a part.
type canvas interface {
	strokes(seen, thick float64, lines ...[]point)

	// shape fills the area inside points.
	shape(seen float64, points ...point)

	// dots draws points of one size.
	dots(seen, r float64, points ...point)

	// circle has one opacity inside and one for its line.
	circle(fill, line, x, y, r float64)

	// box is a filled rectangle with round corners.
	box(seen, x, y, w, h, round float64)

	// tiles draws squares of 9.6 with round corners around their middle points.
	tiles(seen float64, middles []point)
}

// svg writes a figure as text.
type svg struct{ bytes.Buffer }

func (b *svg) path(points []point) {
	for i, q := range points {
		c := " "
		if i == 0 {
			c = "M"
		}
		fmt.Fprintf(b, "%s%.4g %.4g", c, q.x, q.y)
	}
}

func (b *svg) strokes(seen, thick float64, lines ...[]point) {
	fmt.Fprintf(b, `<path stroke-opacity="%.2g" stroke-width="%.2g" d="`, seen, thick)
	for _, l := range lines {
		b.path(l)
	}
	b.WriteString(`"/>`)
}

func (b *svg) shape(seen float64, points ...point) {
	fmt.Fprintf(b, `<path fill="currentColor" stroke="none" fill-opacity="%.2g" d="`, seen)
	b.path(points)
	b.WriteString(`z"/>`)
}

// dots writes a line without a length for each point. With round ends, that is a point.
func (b *svg) dots(seen, r float64, points ...point) {
	fmt.Fprintf(b, `<path stroke-opacity="%.2g" stroke-width="%.3g" d="`, seen, 2*r)
	for _, q := range points {
		fmt.Fprintf(b, "M%.4g %.4gh0", q.x, q.y)
	}
	b.WriteString(`"/>`)
}

func (b *svg) circle(fill, line, x, y, r float64) {
	fmt.Fprintf(b, `<circle cx="%.4g" cy="%.4g" r="%.4g" fill="currentColor" fill-opacity="%.2g" stroke-opacity="%.2g" stroke-width="2.2"/>`, x, y, r, fill, line)
}

func (b *svg) box(seen, x, y, w, h, round float64) {
	fmt.Fprintf(b, `<rect x="%.4g" y="%.4g" width="%.4g" height="%.4g" rx="%.3g" fill="currentColor" fill-opacity="%.2g" stroke="none"/>`, x, y, w, h, round, seen)
}

func (b *svg) tiles(seen float64, middles []point) {
	fmt.Fprintf(b, `<path opacity="%.2g" fill="currentColor" stroke-width="3" d="`, seen)
	for _, q := range middles {
		fmt.Fprintf(b, "M%.4g %.4gh6.6v6.6h-6.6z", q.x-3.3, q.y-3.3)
	}
	b.WriteString(`"/>`)
}

// curve calculates n points for t from 0 to 1.
func curve(n int, f func(t float64) point) []point {
	out := make([]point, n)
	for i := range out {
		out[i] = f(float64(i) / float64(n-1))
	}
	return out
}

func around(r, turn float64) point {
	return point{midX + r*math.Sin(turn), midY - r*math.Cos(turn)}
}

const full = 2 * math.Pi

// draw has a function for each figure.
var draw = map[string]func(*pen){
	// The images of the lines of a grid under a linear map, with the images of the two base vectors.
	"lattice": func(p *pen) {
		a, b, c, d := p.between(15, 21), p.between(3, 7), p.between(-9, 9), p.between(14, 19)
		at := func(x, y float64) point { return point{midX - 8 + a*x + c*y, midY + 8 + b*x - d*y} }
		var grid [][]point
		for i := -8.0; i <= 8; i++ {
			grid = append(grid, []point{at(i, -8), at(i, 8)}, []point{at(-8, i), at(8, i)})
		}
		p.strokes(.3, 1, grid...)
		p.shape(.3, at(0, 0), at(1, 0), at(1, 1), at(0, 1))
		p.strokes(1, 3.4, []point{at(0, 0), at(2, 0)}, []point{at(0, 0), at(0, 2)})
		p.dots(1, 4.2, at(2, 0), at(0, 2))
	},
	// A curve and the rectangles that measure the area under it.
	"area": func(p *pen) {
		high, wide, turn := p.between(18, 34), p.between(24, 36), p.between(0, full)
		f := func(x float64) float64 { return 126 - high*math.Sin(x/wide+turn) - x*.12 }
		n := 7 + p.IntN(7)
		w := 126 / float64(n)
		for i := range n {
			x := 12 + float64(i)*w
			p.box(.3, x, f(x+w/2), w-1.4, 184-f(x+w/2), 0)
		}
		p.line(1, 3.2, curve(50, func(t float64) point { return point{8 + 134*t, f(8 + 134*t)} })...)
	},
	// A torus knot.
	"knot": func(p *pen) {
		kinds := [][2]float64{{2, 3}, {2, 5}, {3, 4}, {3, 5}, {2, 7}}
		k := kinds[p.IntN(len(kinds))]
		turn := p.between(0, full)
		line := curve(170, func(t float64) point {
			return around(37*(1+.4*math.Cos(k[1]*t*full)), k[0]*t*full+turn)
		})
		p.line(.3, 10, line...)
		p.line(1, 3, line...)
	},
	// The whole numbers on a square spiral. The prime numbers are large.
	"ulam": func(p *pen) {
		var small, large []point
		n, x, y, step := 1+p.IntN(40), 0.0, 0.0, 1
		dirs := [4]point{{1, 0}, {0, -1}, {-1, 0}, {0, 1}}
		for d := 0; len(small)+len(large) < 210; d++ {
			for range step {
				q := point{midX + 8.7*x, midY + 8.7*y}
				if prime(n) {
					large = append(large, q)
				} else {
					small = append(small, q)
				}
				n++
				x, y = x+dirs[d%4].x, y+dirs[d%4].y
			}
			step += d % 2
		}
		p.dots(.35, 1.1, small...)
		p.dots(1, 3.1, large...)
	},
	// A generalized Petersen graph.
	"graph": func(p *pen) {
		kinds := [][2]int{{5, 2}, {7, 2}, {8, 3}, {6, 2}, {7, 3}, {9, 2}}
		k := kinds[p.IntN(len(kinds))]
		var out, in []point
		for i := range k[0] {
			turn := full * float64(i) / float64(k[0])
			out, in = append(out, around(54, turn)), append(in, around(29, turn))
		}
		var lines [][]point
		for i := range k[0] {
			lines = append(lines, []point{out[i], out[(i+1)%k[0]]}, []point{out[i], in[i]}, []point{in[i], in[(i+k[1])%k[0]]})
		}
		p.strokes(.7, 1.8, lines...)
		p.dots(1, 4.6, append(out, in...)...)
	},
	// Balls that fell through a board of nails.
	"bell": func(p *pen) {
		coins := 22 + p.IntN(8)
		count := make([]int, coins+1)
		for range 64 {
			at := 0
			for range coins {
				at += p.IntN(2)
			}
			count[at]++
		}
		step := min(8, 105/float64(slices.Max(count)))
		var balls []point
		for i, c := range count {
			for j := range c {
				balls = append(balls, point{midX + (float64(i)-float64(coins)/2)*8, 184 - float64(j)*step})
			}
		}
		p.dots(.92, step*.4, balls...)
	},
	// Three sets.
	"sets": func(p *pen) {
		turn, r, far := p.between(0, full), p.between(30, 37), p.between(18, 26)
		for i := range 3 {
			c := around(far, turn+full*float64(i)/3)
			p.circle(.22, 1, c.x, c.y, r)
		}
	},
	// A wave that moves.
	"wave": func(p *pen) {
		fast, late, at := p.between(7, 13), p.between(.35, .75), p.between(.35, .65)
		for k := range 9 {
			p.line(.4+.07*float64(k), 2, curve(44, func(t float64) point {
				return point{8 + 134*t, 84 + 12*float64(k) + 11*math.Sin(fast*t+late*float64(k))*math.Exp(-9*(t-at)*(t-at))*(1+.12*float64(k))}
			})...)
		}
	},
	// A whole in parts.
	"parts": func(p *pen) {
		first := 1 + p.IntN(3)
		for r := range 4 {
			n := first + r
			on := 1 + p.IntN(max(n-1, 1))
			for i := range n {
				seen := .22
				if i < on {
					seen = .88
				}
				w := 118 / float64(n)
				p.box(seen, 16+float64(i)*w+1.5, 84+25*float64(r), w-3, 21, 4)
			}
		}
	},
	// A field of directions around one point.
	"field": func(p *pen) {
		cx, cy, turn := p.between(50, 100), p.between(112, 148), p.between(.4, 1.5)
		levels := map[int][][]point{}
		for i := range 9 {
			for j := range 8 {
				x, y := 15+15*float64(i), 78+15*float64(j)
				a := math.Atan2(y-cy, x-cx) + turn
				near := int(4 * math.Exp(-((x-cx)*(x-cx)+(y-cy)*(y-cy))/2600))
				dx, dy := 5*math.Cos(a), 5*math.Sin(a)
				levels[near] = append(levels[near], []point{{x - dx, y - dy}, {x + dx, y + dy}})
			}
		}
		for k := range 4 {
			if len(levels[k]) > 0 {
				p.strokes(.4+.2*float64(k), 2.3, levels[k]...)
			}
		}
	},
	// The powers of an element of a cyclic group, as a star.
	"star": func(p *pen) {
		kinds := [][2]int{{7, 2}, {7, 3}, {8, 3}, {9, 2}, {9, 4}, {10, 3}, {11, 3}, {11, 4}, {12, 5}}
		k := kinds[p.IntN(len(kinds))]
		var nodes, way []point
		for i := range k[0] + 1 {
			nodes = append(nodes, around(54, full*float64(i)/float64(k[0])))
			way = append(way, around(54, full*float64(i*k[1])/float64(k[0])))
		}
		p.shape(.18, way...)
		p.line(.35, 1.2, nodes...)
		p.line(1, 2.4, way...)
		p.dots(1, 4.2, nodes...)
	},
	// A cubic curve y^2 = x^3 + ax + b and a line that meets it in three points.
	"cubic": func(p *pen) {
		a, b := p.between(-3, -1.6), p.between(.2, 1.6)
		f := func(x float64) float64 { return x*x*x + a*x + b }
		at := func(x, y float64) point { return point{70 + 24*x, midY - 13.5*y} }
		p.strokes(.35, 1, []point{at(-2.6, 0), at(3.1, 0)}, []point{at(0, -4.2), at(0, 4.2)})
		var up, down []point
		const n = 110
		flush := func(end float64) {
			if len(up) > 1 {
				slices.Reverse(up)
				if end < 0 { // the curve comes back to the axis, so the line closes
					down = append(down, up[0])
				}
				p.line(1, 3, append(up, down...)...)
			}
			up, down = nil, nil
		}
		for i := range n + 1 {
			x := -2.6 + 5.2*float64(i)/n
			v := f(x)
			if v < 0 || math.Sqrt(v) > 4.3 {
				flush(v)
				continue
			}
			up = append(up, at(x, math.Sqrt(v)))
			down = append(down, at(x, -math.Sqrt(v)))
		}
		flush(1)
	},
	// A tree. Each node has two children, or the way ends there.
	"tree": func(p *pen) {
		var lines [][]point
		var nodes, ends []point
		var grow func(q point, wide float64, deep int)
		grow = func(q point, wide float64, deep int) {
			if deep == 5 || deep > 2 && p.IntN(5) == 0 {
				ends = append(ends, q)
				return
			}
			nodes = append(nodes, q)
			for _, side := range []float64{-1, 1} {
				c := point{q.x + side*wide, q.y + 20}
				lines = append(lines, []point{q, c})
				grow(c, wide/2, deep+1)
			}
		}
		grow(point{midX, 82}, 32, 0)
		p.strokes(.6, 1.6, lines...)
		p.dots(1, 2.6, nodes...)
		p.dots(1, 1.6, ends...)
	},
	// The images of circles and rays under a conformal map of the plane.
	"conformal": func(p *pen) {
		u, v := p.between(-.45, .45), p.between(-.45, .45)
		at := func(r, a float64) point {
			// The map (z + w) / (1 + conj(w) z) keeps the disc.
			x, y := r*math.Cos(a), r*math.Sin(a)
			w, z := complex(u, v), complex(x, y)
			q := (z + w) / (1 + complex(u, -v)*z)
			return point{midX + 56*real(q), midY - 56*imag(q)}
		}
		var rays [][]point
		for i := range 12 {
			rays = append(rays, curve(12, func(t float64) point { return at(t, full*float64(i)/12) }))
		}
		p.strokes(.55, 1.3, rays...)
		// The image of a circle about 0 is a circle, and the line through 0 and w has its diameter.
		for i := 1; i <= 5; i++ {
			a, b := at(float64(i)/5, math.Atan2(v, u)), at(-float64(i)/5, math.Atan2(v, u))
			p.circle(0, 1, (a.x+b.x)/2, (a.y+b.y)/2, math.Hypot(a.x-b.x, a.y-b.y)/2)
		}
	},
	// Random walks that start at one point.
	"walk": func(p *pen) {
		for k := range 5 {
			y, way := midY, []point{{10, midY}}
			for i := 1; i <= 46; i++ {
				y += 4.6 * float64(2*p.IntN(2)-1)
				y = min(max(y, 78), 186)
				way = append(way, point{10 + 130*float64(i)/46, y})
			}
			seen, thick := .36, 1.4
			if k == 4 {
				seen, thick = 1, 2.6
			}
			p.line(seen, thick, way...)
		}
		p.dots(1, 4, point{10, midY})
	},
	// A triangle with its medians and the circle around it.
	"triangle": func(p *pen) {
		turn := p.between(0, full)
		c := []point{around(52, turn), around(52, turn+p.between(1.7, 2.3)), around(52, turn+p.between(3.9, 4.6))}
		mid := func(a, b point) point { return point{(a.x + b.x) / 2, (a.y + b.y) / 2} }
		p.circle(0, .6, midX, midY, 52)
		p.shape(.25, c...)
		p.strokes(.6, 1.5, []point{c[0], mid(c[1], c[2])}, []point{c[1], mid(c[0], c[2])}, []point{c[2], mid(c[0], c[1])})
		p.line(1, 2.8, append(c, c[0])...)
		p.dots(1, 4, append(c[:3:3], point{(c[0].x + c[1].x + c[2].x) / 3, (c[0].y + c[1].y + c[2].y) / 3})...)
	},
	// A surface over a square: a saddle, a hill or a wave.
	"saddle": func(p *pen) {
		a, b, c := p.between(.5, 1), p.between(-1, -.5), p.between(-.4, .4)
		at := func(x, y float64) point {
			z := a*x*x + b*y*y + c*x*y
			return point{midX + 40*(x-y), midY + 20*(x+y) - 26*z}
		}
		var lines [][]point
		for i := range 11 {
			k := -1 + float64(i)/5
			lines = append(lines, curve(15, func(t float64) point { return at(k, 2*t-1) }), curve(15, func(t float64) point { return at(2*t-1, k) }))
		}
		p.strokes(.85, 1.3, lines...)
	},
	// The triangle of Pascal modulo a small number. Only the numbers that are not 0 have a point.
	"pascal": func(p *pen) {
		mod := []int{2, 3, 5, 4}[p.IntN(4)]
		row := []int{1}
		levels := map[int][]point{}
		for n := range 24 {
			for k, v := range row {
				if v != 0 {
					levels[v] = append(levels[v], point{midX + 4.9*(float64(k)-float64(n)/2), 76 + 4.7*float64(n)})
				}
			}
			next := make([]int, n+2)
			for k := range next {
				if k > 0 {
					next[k] += row[k-1]
				}
				if k < len(row) {
					next[k] += row[k]
				}
				next[k] %= mod
			}
			row = next
		}
		for v := 1; v < mod; v++ {
			p.dots(1-.62*float64(v-1)/float64(mod-1), 2, levels[v]...)
		}
	},
	// The levels of a function with one lowest point, and the steps that go down to it.
	"levels": func(p *pen) {
		turn, flat := p.between(0, math.Pi), p.between(.35, .6)
		sin, cos := math.Sincos(turn)
		at := func(x, y float64) point { return point{midX + x*cos - y*sin, midY + x*sin + y*cos} }
		for i := 1; i <= 6; i++ {
			r := 10.5 * float64(i)
			p.line(.9-.11*float64(i), 1.7, curve(40, func(t float64) point { return at(r*math.Cos(t*full), r*flat*math.Sin(t*full)) })...)
		}
		x, y := 50.0, 15.0*flat/.5
		way := []point{at(x, y)}
		step := .82 * flat * flat * 2
		for range 9 {
			x, y = x-step*x, y-step*y/(flat*flat)
			way = append(way, at(x, y))
		}
		p.line(1, 2.4, way...)
		p.dots(1, 3, way...)
	},
	// The heights of a table of data.
	"bars": func(p *pen) {
		n := 6 + p.IntN(4)
		w := 122 / float64(n)
		var tops []point
		for i := range n {
			h := 24 + 60*float64(i)/float64(n) + p.between(-14, 18)
			p.box(.35+.6*float64(i)/float64(n), 14+float64(i)*w+1.5, 184-h, w-3, h, 3)
			tops = append(tops, point{14 + (float64(i)+.5)*w, 176 - h})
		}
		p.line(1, 2, tops[0], tops[n-1])
	},
	// A hundred, and a part of it.
	"blocks": func(p *pen) {
		n := 23 + p.IntN(66)
		for _, part := range []struct {
			seen     float64
			from, to int
		}{{.9, 0, n}, {.22, n, 100}} {
			var squares []point
			for i := part.from; i < part.to; i++ {
				squares = append(squares, point{23.8 + 11.4*float64(i%10), 78.8 + 11.4*float64(i/10)})
			}
			p.tiles(part.seen, squares)
		}
	},
	// A spiral that becomes smaller by the same part in each turn, with rays from its middle.
	"spiral": func(p *pen) {
		turns, start := p.between(2.4, 3.6), p.between(0, full)
		at := func(t float64) point { return around(58*math.Exp(-2.9*t), start+turns*full*t) }
		var rays [][]point
		for i := range 25 {
			rays = append(rays, []point{{midX, midY}, at(float64(i) / 24)})
		}
		p.strokes(.35, 1.2, rays...)
		p.line(1, 3, curve(120, at)...)
	},
	// Arrows between objects. Two ways from one corner to the other are the same.
	"arrows": func(p *pen) {
		cols, rows := 3, 2+p.IntN(2)
		at := func(i, j int) point { return point{27 + 48*float64(i), 88 + 90/float64(rows-1)*float64(j)} }
		var lines [][]point
		var nodes []point
		arrow := func(a, b point) {
			d := math.Hypot(b.x-a.x, b.y-a.y)
			ux, uy := (b.x-a.x)/d, (b.y-a.y)/d
			s, e := point{a.x + 9*ux, a.y + 9*uy}, point{b.x - 9*ux, b.y - 9*uy}
			lines = append(lines, []point{s, e}, []point{{e.x - 5*ux + 4*uy, e.y - 5*uy - 4*ux}, e, {e.x - 5*ux - 4*uy, e.y - 5*uy + 4*ux}})
		}
		for j := range rows {
			for i := range cols {
				nodes = append(nodes, at(i, j))
				if i+1 < cols {
					arrow(at(i, j), at(i+1, j))
				}
				if j+1 < rows {
					arrow(at(i, j), at(i, j+1))
				}
			}
		}
		i, j := p.IntN(cols-1), p.IntN(rows-1)
		p.shape(.2, at(i, j), at(i+1, j), at(i+1, j+1), at(i, j+1))
		p.strokes(.85, 1.9, lines...)
		p.dots(1, 4.6, nodes...)
	},
}

func prime(n int) bool {
	for d := 2; d*d <= n; d++ {
		if n%d == 0 {
			return false
		}
	}
	return n > 1
}

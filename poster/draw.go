package poster

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"

	"github.com/tamnd/learn3/cover"
)

// sheet is a picture of one colour on another. Each point has only the amount of ink, so the file has at most 256 colours and is small.
type sheet struct {
	*image.Alpha
	r vector.Rasterizer
}

func newSheet(w, h int) *sheet { return &sheet{Alpha: image.NewAlpha(image.Rect(0, 0, w, h))} }

// place says where a figure stands: its middle, and how many points one unit of it has.
type place struct{ x, y, scale float64 }

// figure draws the figure of a cover. Seen makes all of it weaker.
type figure struct {
	*sheet
	at   place
	seen float64
}

func (f figure) point(p cover.Point) cover.Point {
	return cover.Point{X: f.at.x + (p.X-75)*f.at.scale, Y: f.at.y + (p.Y-127)*f.at.scale}
}

// Line draws each part of a line as an area with two round ends. All areas turn the same way, so they do not cut holes into each other.
func (f figure) Line(seen, thick float64, lines [][]cover.Point) {
	var areas [][]cover.Point
	r := thick / 2 * f.at.scale
	for _, l := range lines {
		if len(l) == 1 {
			p := f.point(l[0])
			areas = append(areas, cover.Box(p.X-r, p.Y-r, 2*r, 2*r, r))
		}
		for i := 1; i < len(l); i++ {
			areas = append(areas, capsule(f.point(l[i-1]), f.point(l[i]), r))
		}
	}
	f.fill(seen*f.seen, areas)
}

// Fill draws areas.
func (f figure) Fill(seen float64, areas [][]cover.Point) {
	out := make([][]cover.Point, len(areas))
	for i, a := range areas {
		for _, p := range a {
			out[i] = append(out[i], f.point(p))
		}
	}
	f.fill(seen*f.seen, out)
}

// capsule is the area around a line from a to b.
func capsule(a, b cover.Point, r float64) []cover.Point {
	const steps = 8
	turn := math.Atan2(b.Y-a.Y, b.X-a.X)
	var out []cover.Point
	for i, p := range []cover.Point{b, a} {
		for k := range steps + 1 {
			sin, cos := math.Sincos(turn + math.Pi*(float64(i)-.5+float64(k)/steps))
			out = append(out, cover.Point{X: p.X + r*cos, Y: p.Y + r*sin})
		}
	}
	return out
}

// fill adds the ink of areas to the sheet. Areas of one call have their ink once where they meet.
func (s *sheet) fill(seen float64, areas [][]cover.Point) {
	box := image.Rectangle{Min: s.Rect.Max, Max: s.Rect.Min}
	for _, a := range areas {
		for _, p := range a {
			box.Min.X, box.Min.Y = min(box.Min.X, int(math.Floor(p.X))), min(box.Min.Y, int(math.Floor(p.Y)))
			box.Max.X, box.Max.Y = max(box.Max.X, int(math.Ceil(p.X))), max(box.Max.Y, int(math.Ceil(p.Y)))
		}
	}
	if box = box.Intersect(s.Rect); box.Empty() {
		return
	}
	// Only the part of the sheet with the areas needs work.
	s.r.Reset(box.Dx(), box.Dy())
	s.r.DrawOp = draw.Src
	for _, a := range areas {
		for i, p := range a {
			if x, y := float32(p.X-float64(box.Min.X)), float32(p.Y-float64(box.Min.Y)); i == 0 {
				s.r.MoveTo(x, y)
			} else {
				s.r.LineTo(x, y)
			}
		}
		s.r.ClosePath()
	}
	part := image.NewAlpha(image.Rect(0, 0, box.Dx(), box.Dy()))
	s.r.Draw(part, part.Rect, image.Opaque, image.Point{})
	for y := range box.Dy() {
		to := s.Pix[s.PixOffset(box.Min.X, box.Min.Y+y):]
		for x, a := range part.Pix[y*part.Stride : y*part.Stride+box.Dx()] {
			if a > 0 {
				to[x] = over(to[x], float64(a)*seen)
			}
		}
	}
}

// over adds ink to a point that has some.
func over(old uint8, more float64) uint8 {
	return uint8(math.Round(float64(old) + (255-float64(old))*min(more, 255)/255)) //nolint:gosec // it is at most 255
}

func ink(seen float64) *image.Uniform {
	return image.NewUniform(color.Alpha{A: uint8(math.Round(255 * max(0, min(seen, 1))))})
}

// fade makes the figure weaker where the words are. Some figures, as a grid, are larger than their place.
func (s *sheet) fade(l layout) {
	wide := s.Rect.Dx()
	from, to := l.side+l.text-20, l.side+l.text+120
	if l.low {
		from, to = l.figure.y+78*l.figure.scale, l.figure.y+60*l.figure.scale
	}
	for i, a := range s.Pix {
		at := float64(i % wide)
		if l.low {
			at = float64(i / wide)
		}
		s.Pix[i] = uint8(float64(a) * max(0, min((at-from)/(to-from), 1)))
	}
}

// add puts the ink of another sheet of the same size on this one.
func (s *sheet) add(o *sheet) {
	for i, a := range o.Pix {
		if a > 0 {
			s.Pix[i] = over(s.Pix[i], float64(a))
		}
	}
}

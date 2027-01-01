// Package poster draws the pictures for sharing: a card with the colour and the figure of a book, a few words and the tiles of a chapter.
//
// A network shows such a picture next to a link, and a person can save it. Everything is in the program: the figures come from the package cover, and the letters from two free fonts. Nothing is asked from another computer.
//
//	b, err := poster.Card{Look: cover.Of("Algebra", "Linear Algebra"), Above: "Linear Algebra", Title: "The rank counts what survives.", Site: "learn3"}.PNG(poster.Wide)
package poster

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/errs"
)

// Format is the shape of a picture.
type Format string

// The formats. Networks show the wide one next to a link. The square one is for a post with a picture, and the tall one is for a story, which a phone shows on its full screen.
const (
	Wide   Format = "wide"
	Square Format = "square"
	Tall   Format = "tall"
)

// Formats returns all formats.
func Formats() []Format { return []Format{Wide, Square, Tall} }

// Size returns the width and the height, and zero for a format that does not exist.
func (f Format) Size() (width, height int) {
	switch f {
	case Wide:
		return 1200, 630
	case Square:
		return 1080, 1080
	case Tall:
		return 1080, 1920
	}
	return 0, 0
}

// Card is what a picture says. Only the title is necessary.
type Card struct {
	Look  cover.Look // the colour and the figure
	Above string     // a short line at the top, as the name of a book, or "Lan learned"
	Title string     // the large words: a title, or the sentence of a person
	Under string     // a short line below the title, as the name of the section
	Tiles []int      // one tile for each section of a chapter, from 0 for a new one to 3 for one that the person keeps
	Facts string     // a short line at the bottom, as "11 concepts, 9 exercises"
	Site  string     // the name of the site
}

// version changes when the same card gets another drawing.
const version = 1

// Hash is a name for the picture of a card. Two cards that differ have two names.
func (c Card) Hash() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d%q", version, []string{c.Look.URL(), c.Above, c.Title, c.Under, fmt.Sprint(c.Tiles), c.Facts, c.Site}))
	return hex.EncodeToString(sum[:8])
}

// layout says where the parts of a card are in a format.
type layout struct {
	side, top, bottom float64 // the empty edges
	text              float64 // the width of the title
	small             float64 // the size of the short lines
	sizes             []float64
	most              int // lines of the title
	figure            place
	low               bool // the title stands above the facts, and the figure has the room over it
}

var layouts = map[Format]layout{
	Wide:   {side: 64, top: 60, bottom: 58, text: 650, small: 30, sizes: []float64{76, 68, 60, 52, 46, 40, 35, 31}, most: 7, figure: place{948, 300, 3.9}},
	Square: {side: 72, top: 72, bottom: 72, text: 936, small: 34, sizes: []float64{92, 82, 72, 64, 56, 48, 42, 37}, most: 6, figure: place{700, 0, 4.9}, low: true},
	Tall:   {side: 84, top: 270, bottom: 360, text: 912, small: 38, sizes: []float64{104, 92, 82, 72, 64, 56, 48, 42}, most: 8, figure: place{600, 0, 6}, low: true},
}

// PNG draws the picture.
func (c Card) PNG(f Format) ([]byte, error) {
	back, err := parse(cover.Colours[c.Look.Subject])
	w, h := f.Size()
	if err != nil || w == 0 {
		return nil, errs.New(errs.Invalid, "there is no such picture")
	}
	front, _ := parse(c.Look.Ink())
	l, s := layouts[f], newSheet(w, h)
	words := newSheet(w, h)
	if title := c.write(words, l); l.low {
		// The figure has all the room between the first line and the title.
		from, to := l.top+l.small*1.8, title-l.small*.6
		l.figure.y = (from + to) / 2
		l.figure.scale = min(l.figure.scale, (to-from)/132)
	}
	if !c.Look.Draw(figure{s, l.figure, .85}) {
		return nil, errs.New(errs.Invalid, "there is no such picture")
	}
	s.fade(l)
	s.add(words)

	p := image.NewPaletted(s.Rect, mix(back, front))
	p.Pix = s.Pix
	var b bytes.Buffer
	err = png.Encode(&b, p)
	return b.Bytes(), err
}

// write puts the words and the tiles on the sheet. It returns where the title begins.
func (c Card) write(s *sheet, l layout) float64 {
	width, height := float64(s.Rect.Dx()), float64(s.Rect.Dy())
	strong, plain := newPen(fonts().strong, l.small), newPen(fonts().regular, l.small)
	above, under, facts, site := clean(c.Above), clean(c.Under), clean(c.Facts), clean(c.Site)

	strong.write(s, l.side, l.top+l.small*.8, .85, strong.short(above, width-2*l.side))
	down := height - l.bottom // the line on which the last words stand
	site = strong.short(site, width/3)
	strong.write(s, width-l.side-strong.width(site), down, 1, site)
	if facts != "" {
		strong.write(s, l.side, down, 1, strong.short(facts, width-3*l.side-strong.width(site)))
		down -= l.small * 1.6
	} else if len(c.Tiles) == 0 {
		down -= l.small * 1.9
	}
	if len(c.Tiles) > 0 {
		down -= c.tiles(s, l, down)
	}
	if under != "" {
		down -= l.small * 1.9
	}

	// The title is as large as its room permits.
	const line = 1.2
	from := l.top + l.small*2.1
	if l.low {
		from = height * .42
	}
	var title *pen
	var lines []string
	for _, size := range l.sizes {
		title = newPen(fonts().strong, size)
		if lines = title.even(clean(c.Title), l.text, min(l.most, int((down-from)/(size*line)))); lines != nil {
			break
		}
	}
	if lines == nil {
		lines = title.cut(clean(c.Title), l.text, max(1, min(l.most, int((down-from)/(title.size*line)))))
	}
	y := from + title.size*.85
	if l.low {
		y = down - (float64(len(lines)-1)*line+.25)*title.size
	}
	for i, text := range lines {
		title.write(s, l.side, y+float64(i)*title.size*line, 1, text)
	}
	plain.write(s, l.side, y+float64(len(lines)-1)*title.size*line+l.small*1.9, .85, plain.short(under, l.text))
	return y - title.size*.85
}

// tiles draws the tiles of a chapter in one row above y. It returns the height that they need.
func (c Card) tiles(s *sheet, l layout, y float64) float64 {
	const most = 24
	size, gap := l.small*.95, l.small*.25
	list := c.Tiles[:min(len(c.Tiles), most)]
	if all := float64(len(list)) * (size + gap); all > l.text {
		size, gap = size*l.text/all, gap*l.text/all
	}
	seen := [...]float64{.28, .55, .8, 1}
	for i, n := range list {
		s.fill(seen[max(0, min(n, 3))], [][]cover.Point{cover.Box(l.side+float64(i)*(size+gap), y-size, size, size, size/4)})
	}
	return size + l.small*.9
}

// parse reads a colour as "#2456d6".
func parse(s string) (c color.RGBA, err error) {
	parts, err := hex.DecodeString(strings.TrimPrefix(s, "#"))
	if err != nil || len(parts) != 3 {
		return c, errs.New(errs.Invalid, "%q is not a colour", s)
	}
	return color.RGBA{parts[0], parts[1], parts[2], 255}, nil
}

// mix returns the colours from back to front for each amount of ink.
func mix(back, front color.RGBA) color.Palette {
	out := make(color.Palette, 256)
	for i := range out {
		part := func(a, b uint8) uint8 { return uint8((int(a)*(255-i) + int(b)*i + 127) / 255) } //nolint:gosec // it is between a and b
		out[i] = color.RGBA{part(back.R, front.R), part(back.G, front.G), part(back.B, front.B), 255}
	}
	return out
}

package poster

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// The letters. Inter has all letters of Vietnamese, and Noto Sans Math has the signs that Inter does not have. Both are free under the SIL Open Font License.
var (
	//go:embed fonts/Inter-Regular.ttf
	regular []byte
	//go:embed fonts/Inter-SemiBold.ttf
	strong []byte
	//go:embed fonts/NotoSansMath-Regular.ttf
	signs []byte
)

// fonts reads the files at the first picture.
var fonts = sync.OnceValue(func() (f struct{ regular, strong, signs *opentype.Font }) {
	for _, x := range []struct {
		to   **opentype.Font
		data []byte
	}{{&f.regular, regular}, {&f.strong, strong}, {&f.signs, signs}} {
		font, err := opentype.Parse(x.data)
		if err != nil {
			panic(fmt.Sprintf("poster: a font in the program is not good: %v", err))
		}
		*x.to = font
	}
	return f
})

// pen writes text in one size. A sign that the font does not have comes from the font of signs.
type pen struct {
	size  float64
	fonts [2]*opentype.Font
	faces [2]font.Face
	buf   sfnt.Buffer
}

func newPen(f *opentype.Font, size float64) *pen {
	p := &pen{size: size, fonts: [2]*opentype.Font{f, fonts().signs}}
	for i, f := range p.fonts {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic(fmt.Sprintf("poster: size %v: %v", size, err)) // only a size of zero or less has an error
		}
		p.faces[i] = face
	}
	return p
}

// face returns the font for a letter, and nil when no font has it. The font of signs has some Arabic letters, but not the forms that a word needs.
func (p *pen) face(r rune) font.Face {
	if !unicode.In(r, unicode.Common, unicode.Latin, unicode.Greek) {
		return nil
	}
	for i, f := range p.fonts {
		if n, err := f.GlyphIndex(&p.buf, r); err == nil && n != 0 {
			return p.faces[i]
		}
	}
	return nil
}

// each goes over the letters of a line. It returns the width of the line.
func (p *pen) each(s string, f func(font.Face, rune, fixed.Int26_6)) float64 {
	var x fixed.Int26_6
	var last rune
	var before font.Face
	for _, r := range s {
		face := p.face(r)
		if face == nil {
			continue
		}
		if face == before {
			x += face.Kern(last, r)
		}
		if f != nil {
			f(face, r, x)
		}
		wide, _ := face.GlyphAdvance(r)
		x += wide
		last, before = r, face
	}
	return float64(x) / 64
}

func (p *pen) width(s string) float64 { return p.each(s, nil) }

// write draws a line of text that stands on y.
func (p *pen) write(on *sheet, x, y, seen float64, s string) {
	color := ink(seen)
	p.each(s, func(f font.Face, r rune, at fixed.Int26_6) {
		d := font.Drawer{Dst: on, Src: color, Face: f, Dot: fixed.Point26_6{X: fixed.Int26_6(x*64) + at, Y: fixed.Int26_6(y * 64)}}
		d.DrawString(string(r))
	})
}

// lines cuts a text into lines that are not wider than wide. It is nil when a word has no room, or when the text needs more than most lines.
func (p *pen) lines(s string, wide float64, most int) []string {
	var out []string
	line := ""
	for _, w := range words(s) {
		if p.width(w) > wide {
			return nil
		}
		if next := strings.TrimSpace(line + " " + w); p.width(next) <= wide {
			line = next
			continue
		}
		out = append(out, line)
		line = w
	}
	if out = append(out, line); len(out) > most {
		return nil
	}
	return out
}

// even cuts a text into the same number of lines as lines, with lines of almost the same length, so the last line is not one word.
func (p *pen) even(s string, wide float64, most int) []string {
	best := p.lines(s, wide, most)
	if len(best) < 2 {
		return best
	}
	low, high := wide/2, wide
	for high-low > p.size/8 {
		half := (low + high) / 2
		if l := p.lines(s, half, len(best)); l != nil {
			best, high = l, half
		} else {
			low = half
		}
	}
	return best
}

// short cuts a text that is too long at the end of a word.
func (p *pen) short(s string, wide float64) string {
	if p.width(s) <= wide {
		return s
	}
	all := words(s)
	for n := len(all) - 1; n > 0; n-- {
		if t := strings.TrimRight(strings.Join(all[:n], " "), ",.;:") + "…"; p.width(t) <= wide {
			return t
		}
	}
	letters := []rune(s)
	for len(letters) > 0 && p.width(string(letters)+"…") > wide {
		letters = letters[:len(letters)-1]
	}
	return string(letters) + "…"
}

// Can reports whether a picture can show all letters of a text. A text in a script that the fonts do not have, as Arabic, cannot be in a picture.
func Can(text string) bool {
	p := newPen(fonts().regular, 20)
	for _, r := range clean(text) {
		if p.face(r) == nil {
			return false
		}
	}
	return true
}

// clean puts a text into one line, and a letter and its marks into one sign.
func clean(s string) string { return strings.Join(words(norm.NFC.String(s)), " ") }

// words cuts a text at its spaces. A space that holds two words together, as in "12 sections", is a part of the word.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) && r != 0xa0 && r != 0x202f })
}

// cut is for a text that is too long in each size. Its last line ends with three points.
func (p *pen) cut(s string, wide float64, most int) []string {
	var out []string
	rest := words(s)
	for len(out) < most-1 && len(rest) > 0 {
		n := 1
		for n < len(rest) && p.width(strings.Join(rest[:n+1], " ")) <= wide {
			n++
		}
		if p.width(rest[0]) > wide {
			break
		}
		out, rest = append(out, strings.Join(rest[:n], " ")), rest[n:]
	}
	if len(rest) > 0 {
		out = append(out, p.short(strings.Join(rest, " "), wide))
	}
	return out
}

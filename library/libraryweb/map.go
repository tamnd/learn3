package libraryweb

import (
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/tamnd/learn3/library/graph"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// picture is a map as an SVG image for one width of the window.
type picture struct {
	Class  string // wide or narrow
	Name   string
	Width  float64
	Height float64
	Boxes  []box
	Lines  []line
}

type box struct {
	URL, Name, Class    string
	X, Y, Width, Height float64
	Left, Top           float64
}

type line struct {
	From, To int
	Path     string
}

// spaces has the sizes of a map. The picture is as wide as the text in a wide window, and as wide as the text on a small phone.
var spaces = map[string]graph.Space{
	"wide":   {Width: 608, Row: 34, Beside: 12, Below: 20, Line: 44},
	"narrow": {Width: 343, Row: 34, Beside: 10, Below: 18, Line: 36},
}

// thing is a concept on a map, with its class: here, early, later or nothing.
type thing struct{ id, class string }

// draw makes the two pictures of some concepts. A line that goes to an early concept is not there, because it does not belong to this picture.
func (b *book) draw(name, address string, things []thing) (list []picture) {
	at := map[string]int{}
	for i, t := range things {
		at[t.id] = i
	}
	var lines [][2]int
	for i, t := range things {
		if strings.HasPrefix(t.class, "early") {
			continue
		}
		for _, id := range b.Concept(t.id).Needs {
			if j, ok := at[id]; ok && j != i {
				lines = append(lines, [2]int{j, i})
			}
		}
	}
	lines = graph.Direct(lines)
	for _, class := range []string{"wide", "narrow"} {
		s := spaces[class]
		boxes := make([]graph.Box, len(things))
		names := make([]string, len(things))
		for i, t := range things {
			names[i] = b.term(b.Concept(t.id)).Plain
			boxes[i] = graph.Box{Width: min(textWidth(names[i])+26, s.Width-2*s.Beside), Early: strings.HasPrefix(t.class, "early")}
		}
		p := picture{Class: class, Name: name, Width: s.Width, Height: graph.Lay(s, boxes, lines)}
		for i, way := range graph.Ways(s, boxes, lines) {
			p.Lines = append(p.Lines, line{lines[i][0], lines[i][1], path(way)})
		}
		for i, t := range things {
			at := boxes[i]
			p.Boxes = append(p.Boxes, box{b.url(address + t.id), names[i], t.class, round(at.X), at.Y, round(at.Width), s.Row, round(at.X - at.Width/2), at.Y - s.Row/2})
		}
		list = append(list, p)
	}
	return list
}

// path writes the way of a line for SVG: a soft curve to each gap, and a straight line through it.
func path(way [][2]float64) string {
	var s strings.Builder
	fmt.Fprintf(&s, "M%g %g", round(way[0][0]), round(way[0][1]))
	for i := 1; i < len(way); i += 2 {
		from, to := way[i-1], way[i]
		half := round((from[1] + to[1]) / 2)
		fmt.Fprintf(&s, "C%g %g %g %g %g %g", round(from[0]), half, round(to[0]), half, round(to[0]), round(to[1]))
		if i+1 < len(way) {
			fmt.Fprintf(&s, "V%g", round(way[i+1][1]))
		}
	}
	return s.String()
}

func round(x float64) float64 { return math.Round(10*x) / 10 }

// textWidth says how wide a name is in the 14 pixels of a map, for the fonts of the usual systems. The name is in the middle of its box, so a small error does not show.
func textWidth(s string) (w float64) {
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Mn, r):
		case strings.ContainsRune("iljI.,:;'|!", r):
			w += 3.8
		case strings.ContainsRune("frt ()-/", r):
			w += 5
		case strings.ContainsRune("mwMW", r):
			w += 12
		case unicode.IsUpper(r):
			w += 9.5
		default:
			w += 8
		}
	}
	return w
}

// defines returns the concepts of a chapter.
func (b *book) defines(c *pack.Chapter) (list []string) {
	for i := range c.Sections {
		list = append(list, b.Defines(c.Sections[i].Path)...)
	}
	return list
}

type mapData struct {
	Up       Link // the volume, or its map when this is the map of a concept
	Name     Name
	Concept  string // the page of the concept in the middle
	Part     bool   // the map does not have everything
	Later    bool
	Chapters []mapChapter
	Rights   Rights
}

type mapChapter struct {
	Link
	Pictures []picture
}

// mapOf shows the map of a volume, or of a concept as "concepts/rank".
func (a *Web) mapOf(w http.ResponseWriter, r *http.Request, b *book, name string) error {
	if id, ok := strings.CutPrefix(name, "concepts/"); ok {
		if c := b.Concept(id); c != nil {
			return a.web.Show(w, r, "map", b.around(c))
		}
		return a.lead(w, r, ref.Ref{Kind: ref.Concept, Key: b.Info.Subject + "/" + id})
	}
	v := b.Volume(name)
	if v == nil {
		return a.lead(w, r, ref.Ref{Kind: ref.Volume, Key: b.Info.Subject + "/" + name})
	}
	d := mapData{Up: b.volume(v), Name: b.name(v.Title), Rights: b.rights()}
	for i := range v.Chapters {
		c := &v.Chapters[i]
		own := b.defines(c)
		if len(own) == 0 {
			continue
		}
		var things []thing
		for _, id := range own {
			for _, n := range b.Concept(id).Needs {
				early := thing{n, "early"}
				if b.Concept(n).Home == "" {
					early.class = "early later"
				}
				if !slices.Contains(own, n) && !slices.Contains(things, early) {
					things = append(things, early)
				}
			}
		}
		for _, id := range own {
			things = append(things, thing{id, ""})
		}
		shown := b.chapter(c, "")
		d.Chapters = append(d.Chapters, mapChapter{shown.Link, b.draw(shown.Name.Plain, "concepts/", things)})
	}
	return a.web.Show(w, r, "map", d)
}

// How many concepts a map has in the first and the second step, at most. Few concepts need more than three others, and some open fifty.
var (
	mapNeeds = [2]int{10, 14}
	mapOpens = [2]int{8, 5}
)

// around makes the map of a concept: two steps back and two steps on.
func (b *book) around(c *pack.Concept) mapData {
	d := mapData{Name: b.term(c), Concept: b.url("concepts/" + c.ID), Rights: b.rights()}
	if p, ok := b.Section(c.Home); ok {
		d.Up = b.volume(p.Volume)
		d.Up.URL = b.url("map/" + p.Volume.Code)
	}
	seen := map[string]bool{c.ID: true}
	things := []thing{{c.ID, "here"}}
	for _, way := range []struct {
		next func(string) []string
		most [2]int
	}{{b.Graph.Needs, mapNeeds}, {b.Graph.Opens, mapOpens}} {
		step := []string{c.ID}
		for _, most := range way.most {
			var next []string
			for _, id := range step {
				for _, n := range way.next(id) {
					if !seen[n] {
						seen[n] = true
						next = append(next, n)
					}
				}
			}
			// The concepts of the book come first, because a reader can go on there now.
			b.Graph.Sort(next)
			slices.SortStableFunc(next, func(x, y string) int { return b.later(x) - b.later(y) })
			if len(next) > most {
				next, d.Part = next[:most], true
			}
			for _, id := range next {
				t := thing{id: id}
				if b.later(id) == 1 {
					t.class, d.Later = "later", true
				}
				things = append(things, t)
			}
			step = next
		}
	}
	d.Chapters = []mapChapter{{Pictures: b.draw(d.Name.Plain, "map/concepts/", things)}}
	last := d.Chapters[0].Pictures
	for i := range last {
		last[i].Boxes[0].URL = d.Concept
	}
	return d
}

// later is 1 for a concept that the book does not define yet, and 0 otherwise.
func (b *book) later(id string) int {
	if b.Concept(id).Home == "" {
		return 1
	}
	return 0
}

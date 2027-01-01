package libraryweb

import (
	"cmp"
	"html/template"
	"math"
	"net/http"
	"slices"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/ui"
)

// fewBooks is the number of covers in a row. The rest of a subject is behind a link.
const fewBooks = 12

// enough of the concepts that a book needs is this part of ten.
const enough = 9

// Book is a book in a row of covers.
type Book struct {
	Ref       ref.Ref
	URL       string
	Name      Name
	Cover     ui.Cover
	Level     string // as in the pack
	Year      int
	Read, All int // how far the viewer is
}

type shelf struct {
	Code  string
	Name  Name
	Books []Book
	All   int
	Here  bool // the page shows only this one
}

type subjectData struct {
	Name    Name
	All     int
	Ready   []Book  // what the viewer can read now
	New     bool    // the viewer read nothing yet, so these are the books to start with
	More    bool    // there are more of them than the row has
	Only    string  // "ready", or the code of a shelf, when the page has a filter
	Names   []shelf // for the filter
	Shelves []shelf
	Rights  Rights
}

func (b *book) ref(kind ref.Kind, name string) ref.Ref {
	return ref.Ref{Kind: kind, Key: b.Info.Subject + "/" + name}
}

// cover returns the front of a book. The English names choose the picture.
func (b *book) cover(v *pack.Volume, read library.Reading) ui.Cover {
	shelf := ""
	for _, s := range b.Shelves {
		if slices.Contains(s.Volumes, v.Code) {
			shelf = b.Text(s.Title, "en")
			break
		}
	}
	name := b.name(v.Title)
	return ui.Cover{Look: cover.Of(shelf, b.Text(v.Title, "en")), Title: name.HTML, Plain: name.Plain, Part: ui.Percent(read.Read, read.All)}
}

// reader is what the pages of the books must know about the viewer.
type reader struct {
	Learner
	begun   map[ref.Ref]library.Reading // how far they are in each book that they began
	books   []library.Reading           // the same, with the last one first
	learned map[ref.Ref]bool            // the books that they learned
}

func (a *Web) reader(r *http.Request) (p reader, err error) {
	p.begun = map[ref.Ref]library.Reading{}
	if a.opt.Learned != nil {
		if p.learned, err = a.opt.Learned(r); err != nil {
			return p, err
		}
	}
	if a.opt.Learner == nil {
		return p, nil
	}
	if p.Learner, err = a.opt.Learner(r); err != nil {
		return p, err
	}
	p.books, err = a.s.Reading(r.Context(), p.Read)
	for _, x := range p.books {
		p.begun[x.Volume] = x
	}
	return p, err
}

// open returns the books that a person reads now: they began them, and did not say that they learned them.
func (p reader) open() []library.Reading {
	return slices.DeleteFunc(slices.Clone(p.books), func(x library.Reading) bool { return p.learned[x.Volume] })
}

// link returns a book for a row of covers. The cover of a learned book has a tick.
func (b *book) link(v *pack.Volume, p reader) Book {
	x := b.ref(ref.Volume, v.Code)
	read := p.begun[x]
	out := Book{Ref: x, URL: b.url(v.Code), Name: b.name(v.Title), Cover: b.cover(v, read), Level: v.Level, Year: v.Year, Read: read.Read, All: read.All}
	if p.learned[x] {
		out.Cover.Part = 100
	}
	return out
}

// ready returns the books that a person can read now and did not begin. The book that uses the most of what they know is the nearest one. A book that needs nothing is always possible, so it is last.
func (b *book) ready(p reader) []Book {
	type near struct {
		*pack.Volume
		met int
	}
	var can []near
	for _, s := range b.Shelves {
		for _, code := range s.Volumes {
			v, x := b.Volume(code), b.ref(ref.Volume, code)
			if _, open := p.begun[x]; v == nil || open || p.learned[x] {
				continue
			}
			needs, met := b.Outside(code), 0
			for _, id := range needs {
				if p.Knows[b.ref(ref.Concept, id)] {
					met++
				}
			}
			if 10*met >= enough*len(needs) {
				can = append(can, near{v, met})
			}
		}
	}
	slices.SortStableFunc(can, func(x, y near) int { return cmp.Compare(y.met, x.met) })
	out := make([]Book, len(can))
	for i, x := range can {
		out[i] = b.link(x.Volume, p)
	}
	return out
}

func (a *Web) subject(w http.ResponseWriter, r *http.Request, b *book) error {
	p, err := a.reader(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	d := subjectData{Name: b.name(b.Info.Title), Rights: b.rights(), New: p.new(), Ready: b.ready(p)}
	if q.Has("ready") {
		d.Only = "ready"
	}
	for _, s := range b.Shelves {
		g := shelf{Code: s.Code, Name: b.name(s.Title), Here: q.Get("shelf") == s.Code}
		if g.Here {
			d.Only = s.Code
		}
		for _, code := range s.Volumes {
			if v := b.Volume(code); v != nil {
				g.Books = append(g.Books, b.link(v, p))
			}
		}
		g.All = len(g.Books)
		d.All += g.All
		if g.All > 0 {
			d.Shelves = append(d.Shelves, g)
		}
	}
	d.Names = slices.Clone(d.Shelves)
	switch d.Only {
	case "":
		if len(d.Ready) == d.All {
			d.Ready = nil // the same covers stand below
		}
		if len(d.Ready) > fewBooks {
			d.Ready, d.More = d.Ready[:fewBooks], true
		}
		for i := range d.Shelves {
			d.Shelves[i].Books = d.Shelves[i].Books[:min(fewBooks, len(d.Shelves[i].Books))]
		}
	case "ready":
		d.Shelves = nil
	default:
		d.Ready = nil
		d.Shelves = slices.DeleteFunc(d.Shelves, func(s shelf) bool { return !s.Here })
	}
	return a.web.Show(w, r, "subject", d)
}

// new says that a person read nothing yet, so the books that are ready are the ones to start with.
func (p reader) new() bool { return len(p.Read) == 0 && len(p.Knows) == 0 }

type volumeData struct {
	me         ref.Ref
	Subject    Link
	Code       string
	Cover      ui.Cover
	Name       Name
	Level      string
	Year       int
	Needs      []Link        // with a mark at a book that the viewer finished
	Map        string        // empty for a volume that defines no concept
	Path       string        // the form for a path to this book, or empty
	Hours, Min int           // how long the book takes: one of them is 0
	Want, More template.HTML // the button to put it on the list, and the lines for the menu
	Tell       string        // where the viewer shares that they read all of it, or empty
	contents
	Rights Rights
}

// Shows returns the book for the preview of a link to the page.
func (d volumeData) Shows() ref.Ref { return d.me }

// part is a chapter on the page of its book.
type part struct {
	Number string
	Name   Name
	Steps  []step
	Tiles  string // for the template function "tiles"
	Open   bool
	Others []other
}

// step is a numbered section.
type step struct {
	Link
	Min  int
	Tile int
	Next bool
}

// other is a page of a chapter that nobody counts, as the notes.
type other struct {
	Link
	Opening bool
}

func (a *Web) volume(w http.ResponseWriter, r *http.Request, b *book, v *pack.Volume) error {
	p, err := a.reader(r)
	if err != nil {
		return err
	}
	me := b.ref(ref.Volume, v.Code)
	read, begun := p.begun[me]
	d := volumeData{
		me:      me,
		Subject: Link{URL: "/" + b.Info.Subject, Name: b.name(b.Info.Title)}, Code: v.Code, Cover: b.cover(v, read), Name: b.name(v.Title), Level: v.Level, Year: v.Year,
		Path: a.forms(r, me).Path, Rights: b.rights(),
	}
	d.Cover.Part = 0 // the page says it with the tiles
	for _, code := range v.Needs {
		if n := b.Volume(code); n != nil {
			l, need := b.volume(n), b.ref(ref.Volume, code)
			x := p.begun[need]
			l.Done = x.All > 0 && x.Read == x.All || p.learned[need]
			d.Needs = append(d.Needs, l)
		}
	}
	c, err := a.contents(r, b, v, p)
	if err != nil {
		return err
	}
	d.contents = c
	if c.Defines {
		d.Map = b.url("map/" + v.Code)
	}
	d.Hours, d.Min = hours(c.Minutes)
	if a.opt.Want != nil {
		if d.Want, d.More, err = a.opt.Want(r, me, begun, begun && read.Read == read.All); err != nil {
			return err
		}
	}
	if a.opt.Tell != nil && begun && read.Read == read.All {
		d.Tell = a.opt.Tell(me)
	}
	return a.web.Show(w, r, "volume", d)
}

// hours returns a long time in hours, and a short one in minutes.
func hours(minutes int) (hours, rest int) {
	if minutes >= 90 {
		return int(math.Round(float64(minutes) / 60)), 0
	}
	return 0, minutes
}

// contents has the chapters of a book, with how far the viewer is.
type contents struct {
	Chapters []part
	Go       *Link // the section to read now, or nothing when the viewer read all
	Begun    bool
	Read     int
	All      int  // the numbered sections
	Minutes  int  // to read all of them
	Left     int  // the minutes for the ones that the viewer did not read
	Defines  bool // the book defines a concept
}

func (a *Web) contents(r *http.Request, b *book, v *pack.Volume, x reader) (d contents, err error) {
	read := x.begun[b.ref(ref.Volume, v.Code)]
	d.Read, d.Begun = read.Read, !read.Volume.IsZero()
	minutes, err := a.s.Minutes(r.Context(), b.Edition, v.Code)
	if err != nil {
		return d, err
	}
	var parts []Part
	for i := range v.Chapters {
		c := &v.Chapters[i]
		d.Defines = d.Defines || len(b.defines(c)) > 0
		p, steps := part{Number: c.Number, Name: b.name(c.Title)}, library.Steps(c)
		for j := range c.Sections {
			s := &c.Sections[j]
			if slices.Contains(steps, s) {
				at := b.ref(ref.Section, s.Path)
				p.Steps = append(p.Steps, step{Link: b.section(s, ""), Min: minutes[s.Path], Next: at == read.Next})
				parts = append(parts, Part{at, b.concepts(s.Path)})
				continue
			}
			p.Others = append(p.Others, other{b.section(s, ""), s.Kind == "opening"})
		}
		d.All += len(p.Steps)
		d.Chapters = append(d.Chapters, p)
	}
	tiles := map[ref.Ref]int{}
	if a.opt.Tiles != nil {
		if tiles, err = a.opt.Tiles(r, parts...); err != nil {
			return d, err
		}
	}
	for i := range d.Chapters {
		p := &d.Chapters[i]
		if len(p.Steps) == 0 {
			continue
		}
		for j := range p.Steps {
			s := &p.Steps[j]
			s.Tile = tiles[s.Ref()]
			d.Minutes += s.Min
			if s.Tile == 0 {
				d.Left += s.Min
			}
			state := byte('0' + s.Tile) //nolint:gosec // a tile is at most 3
			if s.Next {
				state, p.Open, d.Go = 'n', true, &s.Link
			}
			p.Tiles += string(state)
		}
		if a.opt.Tiles == nil {
			p.Tiles = ""
		}
	}
	if first := b.first(v, x); !d.Begun && first >= 0 {
		p := &d.Chapters[first]
		p.Open, d.Go = true, &p.Steps[0].Link
		if i := slices.IndexFunc(p.Others, func(o other) bool { return o.Opening }); i >= 0 {
			d.Go = &p.Others[i].Link
		}
	}
	return d, nil
}

// concepts returns the concepts that a section defines.
func (b *book) concepts(path string) []ref.Ref {
	list := b.Defines(path)
	out := make([]ref.Ref, len(list))
	for i, id := range list {
		out[i] = b.ref(ref.Concept, id)
	}
	return out
}

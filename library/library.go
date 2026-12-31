// Package library keeps the content that people learn: volumes, sections, theorems, exercises and concepts.
//
// The content comes in packs, and the package library/pack reads them. Add installs the pack of a subject next to the edition that people read, and changes to it in one step. The edition before stays, and Back returns to it. People point to the content from their posts and notes, so a name that an edition changes still leads to the right place, and a name that is gone keeps its title.
package library

import (
	"bytes"
	"compress/gzip"
	"context"
	"embed"
	"encoding/json/v2"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/library/graph"
	"github.com/tamnd/learn3/library/pack"
)

//go:embed migrations/*.sql
var files embed.FS

// Options has what the service needs from the program.
type Options struct {
	// Math makes MathML from the formulas. Without it, the pages show the TeX.
	Math doc.Math

	// Subjects has the names of the subjects that the site can have, as "math". Each one is the start of an address, so the pages need this list. Add refuses a pack of another subject. When the list is empty, Add takes all packs.
	Subjects []string

	// IDs makes the ids. All features of one app share it.
	IDs *id.Source

	// Now is the clock.
	Now func() time.Time
}

// Service has all actions on the content.
type Service struct {
	db  *db.DB
	opt Options

	mu      sync.Mutex
	current map[string]*Edition // the last edition that somebody read, by subject
	starts  map[string]string   // the first words of items, for Starts
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.IDs == nil {
		var err error
		if opt.IDs, err = id.NewSource(0, opt.Now); err != nil {
			return nil, err
		}
	}
	return &Service{db: d, opt: opt, current: map[string]*Edition{}, starts: map[string]string{}}, nil
}

// Subjects returns the subjects that the site can have. Current says whether one has content.
func (s *Service) Subjects() []string { return slices.Clone(s.opt.Subjects) }

// Name returns "library".
func (s *Service) Name() string { return "library" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

// Export writes nothing, because the tables have nothing about people.
func (s *Service) Export(context.Context, id.ID, *archive.Folder) error { return nil }

// Erase deletes nothing, because the tables have nothing about people.
func (s *Service) Erase(*db.Tx, id.ID) error { return nil }

// The states of an edition.
const (
	unfinished = 0
	before     = 1
	current    = 2
)

// Edition is one edition of a subject, with everything but the texts and the items. Nobody may change it.
type Edition struct {
	ID      id.ID
	Added   time.Time
	Info    pack.Info
	Shelves []pack.Shelf
	Volumes []pack.Volume
	Graph   *graph.Graph // what each concept needs

	concepts map[string]*pack.Concept
	volumes  map[string]*pack.Volume
	sections map[string]Place    // by path
	labels   map[string]string   // the path of a section by its label
	order    []string            // the paths of all sections
	defines  map[string][]string // the concepts of a section by its path
	outside  map[string][]string // the concepts that a volume needs from other volumes, by its code

	once  sync.Once
	names []goal            // for Search, made at the first call
	terms map[string]string // the concept that each word means, made with the names. It is empty for a word of two concepts

	mu      sync.Mutex
	minutes map[string]map[string]int // for Minutes, by volume and section
}

// numbered says that a section is a step of its volume. The opening, the notes, the exercises and the list of works of a chapter belong to the steps next to them, and nobody counts them.
func numbered(s *pack.Section) bool { return s.Kind == "section" && s.Number != "" }

// Steps returns the numbered sections of a chapter.
func Steps(c *pack.Chapter) (list []*pack.Section) {
	for i := range c.Sections {
		if numbered(&c.Sections[i]) {
			list = append(list, &c.Sections[i])
		}
	}
	return list
}

// Place is a section with the parts of the book around it.
type Place struct {
	Volume  *pack.Volume
	Chapter *pack.Chapter
	Section *pack.Section
	at      int // the index in the order
}

// At is the place of the section in the order of all books of the subject.
func (p Place) At() int { return p.at }

// Volume returns a volume by its code, as "A1", or nil.
func (e *Edition) Volume(code string) *pack.Volume { return e.volumes[code] }

// Concept returns a concept by its id, or nil.
func (e *Edition) Concept(id string) *pack.Concept { return e.concepts[id] }

// Section returns a section by its path or its label. The second result is false when there is none.
func (e *Edition) Section(name string) (Place, bool) {
	if path, ok := e.labels[name]; ok {
		name = path
	}
	p, ok := e.sections[name]
	return p, ok
}

// Defines returns the ids of the concepts that a section defines, by its path, in an order for learning.
func (e *Edition) Defines(path string) []string { return e.defines[path] }

// Outside returns the ids of the concepts that a volume uses and another volume defines, in the order of the first use. A person who knows them can read the volume.
func (e *Edition) Outside(volume string) []string { return e.outside[volume] }

// Around returns the sections before and after a section of the same volume. A place with no Section says that there is none.
func (e *Edition) Around(p Place) (prev, next Place) {
	near := func(i int) Place {
		if i < 0 || i >= len(e.order) {
			return Place{}
		}
		if q := e.sections[e.order[i]]; q.Volume == p.Volume {
			return q
		}
		return Place{}
	}
	return near(p.at - 1), near(p.at + 1)
}

// Text returns a title in a language, or in the language of the source.
func (e *Edition) Text(t pack.Text, lang string) string { return t.In(lang, e.source()) }

func (e *Edition) source() string { return e.Info.Languages[0] }

// index fills the maps and the graph.
func (e *Edition) index(concepts []pack.Concept) (err error) {
	e.concepts, e.volumes = map[string]*pack.Concept{}, map[string]*pack.Volume{}
	e.sections, e.labels = map[string]Place{}, map[string]string{}
	for i := range concepts {
		e.concepts[concepts[i].ID] = &concepts[i]
	}
	for i := range e.Volumes {
		v := &e.Volumes[i]
		e.volumes[v.Code] = v
		for j := range v.Chapters {
			c := &v.Chapters[j]
			for k := range c.Sections {
				s := &c.Sections[k]
				e.sections[s.Path] = Place{v, c, s, len(e.order)}
				e.order = append(e.order, s.Path)
				if s.Label != "" {
					e.labels[s.Label] = s.Path
				}
			}
		}
	}

	// The graph keeps the order of the book when the needs leave a choice. A concept without a home comes at the end.
	order := slices.Clone(concepts)
	place := func(c pack.Concept) int {
		if p, ok := e.sections[c.Home]; ok {
			return p.at
		}
		return len(e.order)
	}
	slices.SortStableFunc(order, func(a, b pack.Concept) int { return place(a) - place(b) })
	nodes := make([]graph.Node, len(order))
	for i, c := range order {
		nodes[i] = graph.Node{ID: c.ID, Needs: c.Needs}
	}
	if e.Graph, err = graph.New(nodes); err != nil {
		return err
	}
	e.defines = map[string][]string{}
	for _, c := range concepts {
		if c.Home != "" {
			e.defines[c.Home] = append(e.defines[c.Home], c.ID)
		}
	}
	for _, list := range e.defines {
		e.Graph.Sort(list)
	}
	e.outside = map[string][]string{}
	home := func(id string) *pack.Volume { return e.sections[e.concepts[id].Home].Volume }
	type use struct{ volume, concept string }
	used := map[use]bool{}
	for _, c := range order {
		v := home(c.ID)
		if v == nil {
			continue
		}
		for _, id := range c.Needs {
			u := use{v.Code, id}
			if from := home(id); from != nil && from != v && !used[u] {
				used[u] = true
				e.outside[v.Code] = append(e.outside[v.Code], id)
			}
		}
	}
	return nil
}

// tables has the files of a pack that an edition keeps as they are. The items have a table of their own, because there are many of them.
var tables = []string{"pack.json", "shelves.json", "volumes.json", "concepts.json", "notation.json", "lean.json"}

type editionRow struct {
	ID      id.ID
	Subject string
	Edition string
	State   int
	Added   time.Time
}

const editionColumns = "id, subject, edition, state, added"

// Current returns the edition that people read. The error is of the kind errs.NotFound when the subject has none.
func (s *Service) Current(ctx context.Context, subject string) (e *Edition, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		e, err = s.now(tx, subject)
		return err
	})
	return e, err
}

// now asks the database each time which edition is the current one, because the command that installs a pack is another process. The edition itself comes from memory.
func (s *Service) now(tx *db.Tx, subject string) (*Edition, error) {
	row, err := tx.One[editionRow]("SELECT "+editionColumns+" FROM library_edition WHERE subject = ? AND state = ?", subject, current)
	if errs.KindOf(err) == errs.NotFound {
		return nil, errs.New(errs.NotFound, "there is no content for this subject")
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.current[subject]; e != nil && e.ID == row.ID {
		return e, nil
	}
	e, err := load(tx, row)
	if err == nil {
		s.current[subject] = e
	}
	return e, err
}

func load(tx *db.Tx, row editionRow) (*Edition, error) {
	e := &Edition{ID: row.ID, Added: row.Added}
	var concepts []pack.Concept
	for name, to := range map[string]any{"pack.json": &e.Info, "shelves.json": &e.Shelves, "volumes.json": &e.Volumes, "concepts.json": &concepts} {
		b, err := file(tx, row.ID, name)
		if err != nil {
			return nil, errs.Wrap(errs.Internal, err, "library: the edition %s of %s has no %s", row.Edition, row.Subject, name)
		}
		if err := json.Unmarshal(b, to); err != nil {
			return nil, err
		}
	}
	if err := e.index(concepts); err != nil {
		return nil, err
	}
	return e, nil
}

// file returns the content of a file. The error is of the kind errs.NotFound when the edition has no such file.
func file(tx *db.Tx, edition id.ID, name string) ([]byte, error) {
	b, err := tx.One[[]byte]("SELECT d.data FROM library_file f JOIN library_data d ON d.hash = f.hash WHERE f.edition = ? AND f.name = ?", edition, name)
	if err != nil {
		return nil, err
	}
	return unzip(b)
}

func unzip(b []byte) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(z)
}

// Summary is one line about an installed edition.
type Summary struct {
	Subject string
	Edition string
	Current bool // people read this one
	Added   time.Time
	Counts  pack.Counts
}

// Editions returns all installed editions: for each subject the current one, and then the one before.
func (s *Service) Editions(ctx context.Context) (list []Summary, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list = nil
		rows, err := tx.All[editionRow]("SELECT "+editionColumns+" FROM library_edition WHERE state <> ? ORDER BY subject, state DESC, id DESC", unfinished)
		if err != nil {
			return err
		}
		for _, r := range rows {
			b, err := file(tx, r.ID, "pack.json")
			if err != nil {
				return err
			}
			var info pack.Info
			if err := json.Unmarshal(b, &info); err != nil {
				return err
			}
			list = append(list, Summary{r.Subject, r.Edition, r.State == current, r.Added, info.Counts})
		}
		return nil
	})
	return list, err
}

// Section returns the text of a section as HTML and the language that it is in. It is the language of the source when there is no translation.
func (s *Service) Section(ctx context.Context, e *Edition, path, lang string) (html, in string, err error) {
	return s.text(ctx, e, lang, func(l string) string { return pack.SectionFile(l, path) })
}

// Answer returns a hint, a solution or an answer in the same way.
func (s *Service) Answer(ctx context.Context, e *Edition, label, kind, lang string) (html, in string, err error) {
	return s.text(ctx, e, lang, func(l string) string { return pack.AnswerFile(l, label, kind) })
}

func (s *Service) text(ctx context.Context, e *Edition, lang string, name func(lang string) string) (html, in string, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		for _, in = range []string{lang, e.source()} {
			b, err := file(tx, e.ID, name(in))
			html = string(b)
			if errs.KindOf(err) != errs.NotFound {
				return err
			}
		}
		return errs.New(errs.NotFound, "there is no such text")
	})
	return html, in, err
}

var figureName = regexp.MustCompile(`^[0-9a-f]{16}\.(?:svg|png)$`)

// Figure returns the bytes of a figure, as "3f1c09a2b47de581.svg", and its type. The name is a hash of the content, so it is the same in all editions.
func (s *Service) Figure(ctx context.Context, name string) (content []byte, kind string, err error) {
	if !figureName.MatchString(name) {
		return nil, "", errs.New(errs.NotFound, "there is no such figure")
	}
	kind = "image/svg+xml"
	if strings.HasSuffix(name, ".png") {
		kind = "image/png"
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		b, err := tx.One[[]byte]("SELECT data FROM library_data WHERE hash = ?", figureHash("figures/"+name))
		if errs.KindOf(err) == errs.NotFound {
			return errs.New(errs.NotFound, "there is no such figure")
		}
		if err == nil {
			content, err = unzip(b)
		}
		return err
	})
	return content, kind, err
}

// Item is a statement, an exercise, a figure or an equation.
type Item struct {
	pack.Item
	Formal []pack.Lean `json:"formal,omitempty"` // its form in Lean, which can have more than one part
}

// Item returns one item of an edition.
func (s *Service) Item(ctx context.Context, e *Edition, label string) (i Item, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		data, err := tx.One[string]("SELECT data FROM library_item WHERE edition = ? AND label = ?", e.ID, label)
		if errs.KindOf(err) == errs.NotFound {
			return errs.New(errs.NotFound, "there is no such theorem or exercise")
		}
		if err != nil {
			return err
		}
		i = Item{}
		return json.Unmarshal([]byte(data), &i)
	})
	return i, err
}

// Items returns the items of a section in the order of the book.
func (s *Service) Items(ctx context.Context, e *Edition, section string) (list []Item, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list = nil
		for data, err := range tx.Rows[string]("SELECT data FROM library_item WHERE edition = ? AND section = ? ORDER BY place", e.ID, section) {
			var i Item
			if err == nil {
				err = json.Unmarshal([]byte(data), &i)
			}
			if err != nil {
				return err
			}
			list = append(list, i)
		}
		return nil
	})
	return list, err
}

// Trains returns the labels of the exercises that train one of some concepts, in the order of the book and at most limit of them.
func (s *Service) Trains(ctx context.Context, e *Edition, limit int, concepts ...string) (list []string, err error) {
	if len(concepts) == 0 {
		return nil, nil
	}
	names := make([]string, len(concepts))
	for i, id := range concepts {
		names[i] = conceptPrefix + id
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[string]("SELECT i.label FROM library_item i WHERE i.edition = ? AND EXISTS (SELECT 1 FROM library_use u WHERE u.edition = i.edition AND u.label = i.label AND u.trains = ? AND u.name {{in texts}}) ORDER BY i.place LIMIT ?", e.ID, true, db.List(names), limit)
		return err
	})
	return list, err
}

// Exercises returns the labels of the exercises and the check questions in some sections, at most limit of them. They are in the order of the sections in the call.
func (s *Service) Exercises(ctx context.Context, e *Edition, limit int, sections ...string) (list []string, err error) {
	if len(sections) == 0 {
		return nil, nil
	}
	type item struct{ Label, Section string }
	var items []item
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		items, err = tx.All[item]("SELECT label, section FROM library_item WHERE edition = ? AND section {{in texts}} AND (label LIKE 'exr:%' OR label LIKE 'chk:%') ORDER BY place", e.ID, db.List(sections))
		return err
	})
	slices.SortStableFunc(items, func(a, b item) int { return slices.Index(sections, a.Section) - slices.Index(sections, b.Section) })
	for _, i := range items[:min(len(items), limit)] {
		list = append(list, i.Label)
	}
	return list, err
}

// Uses says which exercises train a concept, and which other items name it. Both lists have labels in the order of the book, and each one has at most limit of them.
func (s *Service) Uses(ctx context.Context, e *Edition, concept string, limit int) (train, name []string, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		for trains, to := range map[bool]*[]string{true: &train, false: &name} {
			*to, err = tx.All[string]("SELECT u.label FROM library_use u JOIN library_item i ON i.edition = u.edition AND i.label = u.label WHERE u.edition = ? AND u.name = ? AND u.trains = ? ORDER BY i.place LIMIT ?", e.ID, conceptPrefix+concept, trains, limit)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return train, name, err
}

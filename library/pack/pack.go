// Package pack reads and checks a pack, which is one file with the content of one subject in one edition.
//
// The page docs/pack.md describes the format. A pack is a zip file, or a folder with the same files for a test. The tables are read at once, and each text is read when somebody asks for it. The package needs no database, so a tool that writes packs can use it for its tests.
package pack

import (
	"archive/zip"
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
)

// Format is the number of the format that this package reads.
const Format = 1

// MaxFile is the largest size of one file in a pack.
const MaxFile = 64 << 20

// Text is a text in more than one language. The key is the language, as "en".
type Text map[string]string

// In returns the text in a language, or in the second language when it has no translation.
func (t Text) In(lang, source string) string { return cmp.Or(t[lang], t[source]) }

// Info says what a pack is.
type Info struct {
	Format    int             `json:"format"`
	Subject   string          `json:"subject"` // as "math"
	Title     Text            `json:"title"`
	Edition   string          `json:"edition"`   // as "2026.12.27"
	Languages []string        `json:"languages"` // the first one is the language of the source
	License   License         `json:"license"`
	Source    Commit          `json:"source"`
	Lean      Commit          `json:"lean"`
	MadeBy    string          `json:"made_by"`
	Kinds     map[string]Kind `json:"kinds"`
	Counts    Counts          `json:"counts"`
}

// License is the license of the text.
type License struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Holder string `json:"holder"`
}

// Commit is one state of a repository.
type Commit struct {
	URL    string `json:"url"`
	Commit string `json:"commit"`
}

// Kind is a kind of block, as "theorem".
type Kind struct {
	Is   string `json:"is"` // one of Statement, Exercise and Box
	Name Text   `json:"name"`
}

// The ways in which learn3 treats a kind of block.
const (
	Statement = "statement"
	Exercise  = "exercise"
	Box       = "box" // a block without a label
)

// The two kinds of item that each subject has.
const (
	Equation = "equation"
	Figure   = "figure"
)

// Counts are the sizes of the tables.
type Counts struct {
	Volumes  int `json:"volumes"`
	Sections int `json:"sections"`
	Items    int `json:"items"`
	Concepts int `json:"concepts"`
	Figures  int `json:"figures"`
}

// Shelf is a row of volumes.
type Shelf struct {
	Code    string   `json:"code"`
	Title   Text     `json:"title"`
	Volumes []string `json:"volumes"`
}

// Volume is one book.
type Volume struct {
	Code     string    `json:"code"` // as "A1"
	Title    Text      `json:"title"`
	Level    string    `json:"level"` // as "undergraduate"
	Year     int       `json:"year"`
	Needs    []string  `json:"needs"` // the volumes that a reader should know first
	Chapters []Chapter `json:"chapters"`
}

// Chapter is a list of sections. The front matter and the appendices are chapters without a number.
type Chapter struct {
	Number   string    `json:"number"`
	Title    Text      `json:"title"`
	Sections []Section `json:"sections"`
}

// Section is one page of the reader.
type Section struct {
	Path   string            `json:"path"`  // as "A1/02-systems/03-row-reduction"
	Kind   string            `json:"kind"`  // as "section" or "exercises"
	Label  string            `json:"label"` // as "sec:row-reduction"
	Number string            `json:"number"`
	Title  Text              `json:"title"`
	State  map[string]string `json:"state"` // Draft or Reviewed for each translation
}

// The states of a translation.
const (
	Draft    = "draft"
	Reviewed = "reviewed"
)

// Concept is one idea with a name.
type Concept struct {
	ID       string              `json:"id"`
	Term     Text                `json:"term"`
	Forms    map[string][]string `json:"forms"`     // other forms of the term, as the plural
	Home     string              `json:"home"`      // the path of the section that defines it, or empty
	Needs    []string            `json:"needs"`     // the concepts that come directly before it
	FirstMet string              `json:"first_met"` // a volume or a section
}

// Names returns all forms of the name of a concept, in all languages. A translation can keep the English name.
func (c *Concept) Names() []string {
	return slices.Concat(slices.Collect(maps.Values(c.Term)), slices.Concat(slices.Collect(maps.Values(c.Forms))...))
}

// Item is a part of a text with a label: a statement, an exercise, a figure or an equation.
type Item struct {
	Label    string   `json:"label"` // as "thm:rank-nullity"
	Kind     string   `json:"kind"`
	Number   string   `json:"number"`
	Section  string   `json:"section"`
	Title    Text     `json:"title"`
	Level    int      `json:"level"`    // from 1 to 4 for an exercise
	Answers  []string `json:"answers"`  // of Hint, Solution and Answer
	Concepts []string `json:"concepts"` // what an exercise trains
	Uses     []string `json:"uses"`     // labels, and concepts as "concept:rank"
	Lean     bool     `json:"lean"`
	Compute  bool     `json:"compute"`
}

// The kinds of answers.
const (
	Hint     = "hint"
	Solution = "solution"
	Answer   = "answer"
)

// Symbol is an entry of the notation.
type Symbol struct {
	Latex   string `json:"latex"`
	Meaning Text   `json:"meaning"`
	Concept string `json:"concept"`
	Volume  string `json:"volume"`
}

// Lean is the formal form of an item.
type Lean struct {
	Label     string `json:"label"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	State     string `json:"state"` // Complete, Open or Stated
	Statement string `json:"statement"`
	File      string `json:"file"`
	Line      int    `json:"line"`
}

// The states of a Lean entry.
const (
	Complete = "complete" // a proof without a gap
	Gap      = "open"     // a proof with "sorry"
	Stated   = "stated"   // no proof
)

// Moved has the new name for each name that is no longer in the pack.
type Moved struct {
	Labels   map[string]string `json:"labels"`
	Sections map[string]string `json:"sections"`
	Concepts map[string]string `json:"concepts"`
}

// Pack is an open pack. It can be used by many goroutines.
type Pack struct {
	Info     Info
	Shelves  []Shelf
	Volumes  []Volume
	Concepts []Concept
	Items    []Item
	Symbols  []Symbol
	Lean     []Lean
	Moved    Moved

	files fs.FS
	close func() error
}

// Open opens a pack, or a folder with the files of a pack. Close it at the end.
func Open(name string) (*Pack, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return Read(os.DirFS(name))
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		return nil, fmt.Errorf("%s is not a pack: %w", name, err)
	}
	p, err := Read(z)
	if err != nil {
		return nil, errors.Join(err, z.Close())
	}
	p.close = z.Close
	return p, nil
}

// Read reads the tables of a pack.
func Read(files fs.FS) (*Pack, error) {
	p := &Pack{files: files}
	for _, t := range []struct {
		name     string
		to       any
		optional bool
	}{
		{"pack.json", &p.Info, false},
		{"shelves.json", &p.Shelves, false},
		{"volumes.json", &p.Volumes, false},
		{"concepts.json", &p.Concepts, false},
		{"items.json", &p.Items, false},
		{"notation.json", &p.Symbols, true},
		{"lean.json", &p.Lean, true},
		{"redirects.json", &p.Moved, true},
	} {
		b, err := p.read(t.name)
		if t.optional && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("this is not a pack: %w", err)
		}
		if err := json.Unmarshal(b, t.to); err != nil {
			return nil, fmt.Errorf("%s: %w", t.name, err)
		}
		// The other tables of a newer format can have any form, so they are not read.
		if t.name == "pack.json" && p.Info.Format != Format {
			return nil, fmt.Errorf("this pack has the format %d, and this version of learn3 reads the format %d", p.Info.Format, Format)
		}
	}
	return p, nil
}

// Close closes the file of the pack.
func (p *Pack) Close() error {
	if p.close == nil {
		return nil
	}
	return p.close()
}

func (p *Pack) read(name string) ([]byte, error) {
	f, err := p.files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err == nil && len(b) > MaxFile {
		err = fmt.Errorf("%s has more than %d MB", name, MaxFile>>20)
	}
	return b, err
}

// Source is the language of the source, as "en".
func (p *Pack) Source() string {
	if len(p.Info.Languages) == 0 {
		return ""
	}
	return p.Info.Languages[0]
}

// SectionFile is the name of the file with the text of a section.
func SectionFile(lang, path string) string { return "sections/" + lang + "/" + path + ".html" }

// AnswerFile is the name of the file with an answer. The kind is Hint, Solution or Answer.
func AnswerFile(lang, label, kind string) string {
	return "answers/" + lang + "/" + strings.Replace(label, ":", "/", 1) + "." + kind + ".html"
}

// Section returns the text of a section. The error is fs.ErrNotExist when there is no translation.
func (p *Pack) Section(lang, path string) (string, error) { return p.text(SectionFile(lang, path)) }

// Answer returns the text of a hint, a solution or an answer.
func (p *Pack) Answer(lang, label, kind string) (string, error) {
	return p.text(AnswerFile(lang, label, kind))
}

func (p *Pack) text(name string) (string, error) {
	b, err := p.File(name)
	return string(b), err
}

// File returns the content of any file of the pack. The error is fs.ErrNotExist when there is no such file.
func (p *Pack) File(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, fmt.Errorf("%q: %w", name, fs.ErrNotExist)
	}
	return p.read(name)
}

// Figures returns the names of all figures.
func (p *Pack) Figures() ([]string, error) {
	entries, err := fs.ReadDir(p.files, "figures")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if name := "figures/" + e.Name(); figureName.MatchString(name) {
			names = append(names, name)
		}
	}
	return names, err
}

// Picture returns the bytes of a figure, as "figures/3f1c09a2b47de581.svg".
func (p *Pack) Picture(name string) ([]byte, error) {
	if !figureName.MatchString(name) {
		return nil, fmt.Errorf("%q: %w", name, fs.ErrNotExist)
	}
	return p.read(name)
}

// Sections goes through all sections in the order of the volumes.
func (p *Pack) Sections(yield func(*Volume, *Section) bool) {
	for i := range p.Volumes {
		v := &p.Volumes[i]
		for _, c := range v.Chapters {
			for j := range c.Sections {
				if !yield(v, &c.Sections[j]) {
					return
				}
			}
		}
	}
}

// Package doc reads and shows the one text format of learn3: Markdown with formulas, references, tags and blocks.
//
// Showing a text has two steps. Render makes HTML that can be stored, with a mark for each reference. Fill puts the titles and links of the references into it for one viewer, because a title can change and one viewer can see a thing that another cannot.
//
// HTML in the source is shown as text. All HTML in the result comes from this package.
package doc

import (
	"bytes"
	"iter"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/tamnd/learn3/ref"
)

// Version changes when Render gives other HTML for the same text. Store it with the HTML, and render again when it is old.
const Version = 3

// Profile says which forms a text can have.
type Profile struct {
	// Subject is the subject of a label that does not name one, as "math".
	Subject string
	// Structure allows headings, tables and lines between parts.
	Structure bool
	// Blocks has the kinds of blocks, as "theorem".
	Blocks []string
	// Line is for a short text in one line, as a choice of a poll. It can have formulas, code and emphasis, but no links, because the line can be a button. The result has no paragraph around it.
	Line bool
	// Breaks makes each new line in the source a new line in the result.
	Breaks bool
	// Formulas is the largest number of formulas. More of them stay as source.
	Formulas int
}

// The profiles of learn3.
var (
	Message = Profile{Blocks: []string{"spoiler"}, Breaks: true, Formulas: 50}
	Post    = Profile{Blocks: []string{"spoiler"}, Breaks: true, Formulas: 50}
	Page    = Profile{Blocks: []string{"theorem", "lemma", "proposition", "corollary", "definition", "proof", "example", "remark", "spoiler"}, Structure: true, Formulas: 500}
	Answer  = Profile{Blocks: Page.Blocks, Breaks: true, Formulas: 200} // a question, or an answer to it. There are many of them on a page, so they have no headings
	Line    = Profile{Line: true, Formulas: 10}
	Note    = Profile{Blocks: append(slices.Clone(Page.Blocks), "card"), Structure: true, Formulas: 500}
)

// In returns the profile with a subject for labels.
func (p Profile) In(subject string) Profile {
	p.Subject = subject
	return p
}

// MaxFormula is the largest number of characters in one formula.
const MaxFormula = 4000

// Problem is a place in the source that the writer should look at. The text around it is still shown.
type Problem struct {
	Line    int    `json:"line"`   // from 1
	Column  int    `json:"column"` // from 1, in characters
	Message string `json:"message"`
}

// Doc is a text that was read.
type Doc struct {
	profile Profile
	source  []byte
	root    ast.Node
	lines   []int // where each line starts
	at      []problemAt
}

type problemAt struct {
	pos int
	msg string
}

var (
	plain  = newParser(false)
	lines  = newLineParser()
	pages  = newParser(true)
	docKey = parser.NewContextKey()
)

func newParser(structure bool) parser.Parser {
	blocks := []util.PrioritizedValue{
		util.Prioritized(parser.NewListParser(), 300),
		util.Prioritized(parser.NewListItemParser(), 400),
		util.Prioritized(parser.NewCodeBlockParser(), 500),
		util.Prioritized(mathBlocks{}, 600),
		util.Prioritized(divs{}, 650),
		util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
		util.Prioritized(parser.NewBlockquoteParser(), 800),
		util.Prioritized(parser.NewParagraphParser(), 1000),
	}
	inlines := []util.PrioritizedValue{
		util.Prioritized(parser.NewCodeSpanParser(), 100),
		util.Prioritized(dollars{}, 120),
		util.Prioritized(wikiLinks{}, 150),
		util.Prioritized(parser.NewLinkParser(), 200),
		util.Prioritized(parser.NewAutoLinkParser(), 300),
		util.Prioritized(marks{parser.NewEmphasisParser()}, 500),
		util.Prioritized(marks{extension.NewStrikethroughParser()}, 500),
		util.Prioritized(ats{}, 600),
		util.Prioritized(hashes{}, 600),
		util.Prioritized(extension.NewLinkifyParser(extension.WithLinkifyAllowedProtocols([]string{"http:", "https:"})), 999),
	}
	paragraphs := parser.DefaultParagraphTransformers()
	opts := []parser.Option{}
	if structure {
		blocks = append(blocks,
			util.Prioritized(underlined{parser.NewSetextHeadingParser()}, 100),
			util.Prioritized(parser.NewThematicBreakParser(), 200),
			util.Prioritized(parser.NewATXHeadingParser(), 600))
		paragraphs = append(paragraphs, util.Prioritized(extension.NewTableParagraphTransformer(), 200))
		opts = append(opts, parser.WithASTTransformers(util.Prioritized(extension.NewTableASTTransformer(), 0)))
	}
	opts = append(opts, parser.WithBlockParsers(blocks...), parser.WithInlineParsers(inlines...), parser.WithParagraphTransformers(paragraphs...))
	return parser.NewParser(opts...)
}

func newLineParser() parser.Parser {
	return parser.NewParser(
		parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
		parser.WithInlineParsers(
			util.Prioritized(parser.NewCodeSpanParser(), 100),
			util.Prioritized(dollars{}, 120),
			util.Prioritized(marks{parser.NewEmphasisParser()}, 500),
		))
}

// Parse reads a text. It never fails: what it cannot read stays as text, with a problem that says where.
func Parse(src string, p Profile) (*Doc, []Problem) {
	src = strings.ToValidUTF8(strings.ReplaceAll(src, "\r\n", "\n"), "\uFFFD")
	d := &Doc{profile: p, source: []byte(src), lines: []int{0}}
	for i, c := range d.source {
		if c == '\n' {
			d.lines = append(d.lines, i+1)
		}
	}
	pc := parser.NewContext()
	pc.Set(docKey, d)
	md := plain
	switch {
	case p.Line:
		md = lines
	case p.Structure:
		md = pages
	}
	d.root = md.Parse(text.NewReader(d.source), parser.WithContext(pc))
	return d, d.problems(d.at)
}

// marks limits the marks for emphasis in one paragraph. The library compares them with each other, so without a limit a text of 150,000 characters could take minutes.
type marks struct{ parser.InlineParser }

const maxMarks = 2000

var marksKey = parser.NewContextKey()

func (m marks) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	n, _ := pc.Get(marksKey).(int)
	if pc.LastDelimiter() == nil {
		n = 0
	}
	if n >= maxMarks {
		return nil
	}
	pc.Set(marksKey, n+1)
	return m.InlineParser.Parse(parent, block, pc)
}

func (d *Doc) problem(pos int, msg string) { d.at = append(d.at, problemAt{pos, msg}) }

// maxProblems is the largest number of problems in one result. Those are the first ones in the text.
const maxProblems = 100

func (d *Doc) problems(at []problemAt) []Problem {
	var out []Problem
	slices.SortStableFunc(at, func(a, b problemAt) int { return a.pos - b.pos })
	for _, a := range at[:min(len(at), maxProblems)] {
		line, col := d.place(a.pos)
		out = append(out, Problem{Line: line, Column: col, Message: a.msg})
	}
	return out
}

func (d *Doc) place(pos int) (line, col int) {
	pos = min(max(pos, 0), len(d.source))
	i, ok := slices.BinarySearch(d.lines, pos)
	if !ok {
		i--
	}
	return i + 1, utf8.RuneCount(d.source[d.lines[i]:pos]) + 1
}

// Refs returns the references in the text, each one once, in the order of the text.
func (d *Doc) Refs() []ref.Ref {
	var out []ref.Ref
	seen := map[ref.Ref]bool{}
	add := func(r ref.Ref) {
		if !r.IsZero() && r.Kind != ref.Tag && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	d.walk(func(n ast.Node) bool {
		switch n := n.(type) {
		case *refNode:
			add(n.ref)
		case *div:
			add(n.ref)
		}
		return true
	})
	return out
}

// Tags returns the free tags in the text without "#", each one once.
func (d *Doc) Tags() []string {
	var out []string
	d.walk(func(n ast.Node) bool {
		if n, ok := n.(*refNode); ok && n.ref.Kind == ref.Tag && !slices.Contains(out, n.ref.Key) {
			out = append(out, n.ref.Key)
		}
		return true
	})
	return out
}

// Block is a part of the text between "::: kind" and ":::".
type Block struct {
	Kind   string
	Title  string  // the words after the kind
	Ref    ref.Ref // the exercise of a spoiler
	Source string
	Line   int
}

// Blocks returns the blocks of a kind in the order of the text.
func (d *Doc) Blocks(kind string) iter.Seq[Block] {
	return func(yield func(Block) bool) {
		more := true
		d.walk(func(n ast.Node) bool {
			if b, ok := n.(*div); ok && more && b.kind == kind && b.allowed {
				line, _ := d.place(b.start)
				more = yield(Block{Kind: kind, Title: b.title, Ref: b.ref, Source: string(d.source[b.from:max(b.from, b.to)]), Line: line})
			}
			return more
		})
	}
}

// Sides returns the question and the answer of a card. A line with "---" divides them. Without it, there is no answer.
func (b Block) Sides() (front, back string) {
	open := "" // the first letters of the line that began a code block or a formula
	at := 0
	for line := range strings.Lines(b.Source) {
		s := strings.TrimSpace(line)
		switch {
		case open != "":
			if strings.HasPrefix(s, open) || open == "$$" && strings.HasSuffix(s, open) {
				open = ""
			}
		case strings.HasPrefix(s, "```"), strings.HasPrefix(s, "~~~"):
			open = s[:3]
		case strings.HasPrefix(s, "$$") && (len(s) == 2 || !strings.HasSuffix(s, "$$")):
			open = "$$"
		case len(s) >= 3 && strings.Trim(s, "-") == "":
			return strings.TrimSpace(b.Source[:at]), strings.TrimSpace(b.Source[at+len(line):])
		}
		at += len(line)
	}
	return strings.TrimSpace(b.Source), ""
}

// Copy returns the source for a text of another kind. It leaves out the closed blocks of the kind without, and a link as [[rank]] becomes its words when plain says so.
func (d *Doc) Copy(without string, plain func(ref.Ref) bool) string {
	var b strings.Builder
	from := 0
	put := func(start, end int, words string) {
		if start >= from {
			b.Write(d.source[from:start])
			b.WriteString(words)
			from = end
		}
	}
	d.walk(func(n ast.Node) bool {
		switch n := n.(type) {
		case *div:
			if n.kind == without && n.closed {
				put(n.start, n.end, "")
				return false
			}
		case *refNode:
			if end := n.at + len(n.written); strings.HasPrefix(n.written, "[[") && string(d.source[n.at:min(end, len(d.source))]) == n.written && plain(n.ref) {
				put(n.at, end, n.text)
			}
		}
		return true
	})
	put(len(d.source), len(d.source), "")
	return b.String()
}

// Pictures returns the ids of the uploaded pictures in the text.
func (d *Doc) Pictures() []string {
	var out []string
	d.walk(func(n ast.Node) bool {
		if n, ok := n.(*ast.Image); ok {
			if id, ok := pictureID(n.Destination); ok && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return true
	})
	return out
}

// Links returns the addresses of the links to other sites and to mail, as they are in the HTML.
func (d *Doc) Links() []string {
	var out []string
	d.walk(func(n ast.Node) bool {
		if u := target(n, d.source); safeLink(u) && u[0] != '#' && !slices.Contains(out, u) {
			out = append(out, u)
		}
		return true
	})
	return out
}

// Heading is a heading of a page.
type Heading struct {
	Level int // 1 for a main part. When a text begins with "##" or leaves out a level, the levels here have no hole.
	Text  string
	ID    string // the id of the element
}

// Headings returns the headings, for a table of contents.
func (d *Doc) Headings() []Heading {
	var out []Heading
	var above []int // the levels in the text of the parts around this place
	used := map[string]int{}
	d.walk(func(n ast.Node) bool {
		if h, ok := n.(*ast.Heading); ok {
			for len(above) > 0 && above[len(above)-1] >= h.Level {
				above = above[:len(above)-1]
			}
			above = append(above, h.Level)
			t := strings.TrimSpace(d.textOf(h))
			s := "h-" + Slug(t)
			used[s]++
			if k := used[s]; k > 1 {
				s += "." + itoa(k)
			}
			out = append(out, Heading{Level: len(above), Text: t, ID: s})
			return false
		}
		return true
	})
	return out
}

// MaySpoil returns the exercises that the text can give away: it names them, and it has a proof or a long formula that is not in a spoiler.
func (d *Doc) MaySpoil() []ref.Ref {
	var named, hidden []ref.Ref
	open := false
	d.walk(func(n ast.Node) bool {
		switch n := n.(type) {
		case *refNode:
			if n.ref.Kind == ref.Exercise && !slices.Contains(named, n.ref) {
				named = append(named, n.ref)
			}
		case *div:
			if n.kind == "spoiler" && n.allowed {
				hidden = append(hidden, n.ref)
				return false
			}
			open = open || n.kind == "proof"
		case *mathNode:
			open = open || n.display && len(n.tex) > 80
		case *mathBlock:
			open = open || len(n.tex(d.source)) > 80
		}
		return true
	})
	if !open {
		return nil
	}
	return slices.DeleteFunc(named, func(r ref.Ref) bool { return slices.Contains(hidden, r) })
}

// Text returns the text without marks, for search and previews. The text in a spoiler is left out.
func (d *Doc) Text() string {
	lines := strings.Split(d.textOf(d.root), "\n")
	lines = slices.DeleteFunc(lines, func(s string) bool { return strings.TrimSpace(s) == "" })
	return strings.Join(lines, "\n")
}

func (d *Doc) textOf(root ast.Node) string {
	var b strings.Builder
	write := func(s string) bool { b.WriteString(s); return true }
	d.words(root, write, write)
	return b.String()
}

// words gives the text of a part to text, and the TeX of each formula to math, in their order. It stops when one of them returns false.
func (d *Doc) words(root ast.Node, text, math func(string) bool) {
	lines := func(n ast.Node) bool {
		for i := range n.Lines().Len() {
			s := n.Lines().At(i)
			if !text(string(s.Value(d.source))) {
				return false
			}
		}
		return true
	}
	_ = ast.Walk(root, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		next, on := ast.WalkContinue, true
		if !in {
			if n.Type() == ast.TypeBlock {
				on = text("\n")
			}
		} else {
			switch n := n.(type) {
			case *ast.Text:
				s := n.Segment.Value(d.source)
				if !n.IsRaw() {
					s = unescape(s)
				}
				on = text(string(s))
				if on && (n.SoftLineBreak() || n.HardLineBreak()) {
					on = text(" ")
				}
			case *ast.String:
				on = text(string(n.Value))
			case *ast.AutoLink:
				on = text(string(n.Label(d.source)))
			case *mathNode:
				on = math(n.tex)
			case *mathBlock:
				on = math(n.tex(d.source)) && text(n.tail)
			case *refNode:
				on = text(n.words())
			case *ast.FencedCodeBlock, *ast.CodeBlock:
				on = lines(n)
			case *div:
				if n.kind == "spoiler" && n.allowed {
					next, on = ast.WalkSkipChildren, text("(hidden)\n")
				} else {
					on = text(n.title + "\n")
				}
			}
		}
		if !on {
			next = ast.WalkStop
		}
		return next, nil
	})
}

func writeLines(b *strings.Builder, n ast.Node, src []byte) {
	for i := range n.Lines().Len() {
		s := n.Lines().At(i)
		b.Write(s.Value(src))
	}
}

// walk calls fn for each node in order. When fn returns false, the children are left out.
func (d *Doc) walk(fn func(ast.Node) bool) {
	_ = ast.Walk(d.root, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if in && !fn(n) {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}

func unescape(b []byte) []byte {
	if bytes.IndexByte(b, '\\') < 0 && bytes.IndexByte(b, '&') < 0 {
		return b
	}
	return util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(b)))
}

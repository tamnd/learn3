// Package plain makes a text for a terminal from the HTML that the package doc and the library make.
package plain

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Clean removes the characters that can move the cursor of a terminal or change the direction of the text. Each run of spaces and line ends becomes one space.
func Clean(s string) string { return strings.Join(strings.Fields(safe(s)), " ") }

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
}

// Text returns the text of some HTML in lines of at most width characters. A word that is longer has a line of its own. There is an empty line between two blocks, and no line end after the last one.
func Text(fragment string, width int) string {
	nodes, err := html.ParseFragment(strings.NewReader(fragment), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "" // only the reader can give an error, and a string has none
	}
	p := &page{width: max(width, 20)}
	for _, n := range nodes {
		p.node(n)
	}
	p.flush()
	return strings.ReplaceAll(strings.Join(p.lines, "\n"), "\u00a0", " ")
}

type page struct {
	width  int
	lines  []string
	words  strings.Builder // of the block that is not in lines yet
	indent string          // before each line
	mark   string          // before the first line of an item, in place of the end of indent
	tight  bool            // no empty line before the next block
}

// node adds one node of HTML.
func (p *page) node(n *html.Node) {
	if n.Type == html.TextNode {
		p.words.WriteString(safe(n.Data))
		return
	}
	if n.Type != html.ElementNode || hidden(n) {
		return
	}
	switch n.DataAtom {
	case atom.Math:
		if value(n, "display") != "block" {
			text := formula(n)
			if length(text) <= p.width/3 {
				text = strings.ReplaceAll(text, " ", "\u00a0") // a short formula stays on one line
			}
			p.words.WriteString(text)
			return
		}
		p.flush()
		p.deeper("    ", func() {
			for _, line := range lines(n) {
				p.words.WriteString(line)
				p.flush()
				p.tight = true
			}
			p.tight = false
		})
	case atom.Br:
		p.flush()
		p.tight = true
	case atom.Img:
		p.words.WriteString(safe(value(n, "alt")))
	case atom.Pre:
		p.flush()
		p.gap()
		for line := range strings.SplitSeq(strings.TrimRight(safe(words(n)), "\n"), "\n") {
			p.lines = append(p.lines, p.indent+"    "+line)
		}
	case atom.Ul, atom.Ol:
		p.list(n)
	case atom.Table:
		p.table(n)
	case atom.Blockquote, atom.Dd:
		p.flush()
		p.deeper("  ", func() { p.inside(n) })
	case atom.P, atom.Div, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Section, atom.Article, atom.Aside, atom.Header, atom.Footer, atom.Figure, atom.Figcaption, atom.Details, atom.Summary, atom.Dl, atom.Dt, atom.Li, atom.Hr:
		p.flush()
		p.inside(n)
		p.flush()
	default:
		p.inside(n)
	}
}

func (p *page) inside(n *html.Node) {
	for c := range n.ChildNodes() {
		p.node(c)
	}
}

// deeper calls fn with more space at the start of each line.
func (p *page) deeper(by string, fn func()) {
	old := p.indent
	p.indent += by
	fn()
	p.flush()
	p.indent = old
}

func (p *page) list(n *html.Node) {
	p.flush()
	number, err := strconv.Atoi(value(n, "start"))
	if err != nil {
		number = 1
	}
	first := true
	for c := range n.ChildNodes() {
		if c.DataAtom != atom.Li {
			continue
		}
		mark := "• "
		if n.DataAtom == atom.Ol {
			mark = strconv.Itoa(number) + ". "
			number++
		}
		p.tight = !first
		first = false
		p.deeper(strings.Repeat(" ", length(mark)), func() {
			p.mark = mark
			p.inside(c)
		})
		p.mark = ""
	}
	p.tight = false
}

func (p *page) table(n *html.Node) {
	p.flush()
	var rows [][]string
	var widths []int
	for d := range n.Descendants() {
		if d.DataAtom != atom.Tr {
			continue
		}
		var cells []string
		for c := range d.ChildNodes() {
			if c.DataAtom != atom.Td && c.DataAtom != atom.Th {
				continue
			}
			cell := Clean(Text(inner(c), 1<<20))
			if len(cells) == len(widths) {
				widths = append(widths, 0)
			}
			widths[len(cells)] = max(widths[len(cells)], length(cell))
			cells = append(cells, cell)
		}
		rows = append(rows, cells)
	}
	if len(rows) > 0 {
		p.gap()
	}
	for _, cells := range rows {
		line := p.indent
		for i, cell := range cells {
			line += cell + strings.Repeat(" ", widths[i]-length(cell)+2)
		}
		p.lines = append(p.lines, strings.TrimRight(line, " "))
	}
}

// inner returns the HTML in a node.
func inner(n *html.Node) string {
	var b strings.Builder
	for c := range n.ChildNodes() {
		_ = html.Render(&b, c) // a strings.Builder gives no error
	}
	return b.String()
}

// gap ends the block before the next one.
func (p *page) gap() {
	if len(p.lines) > 0 && !p.tight {
		p.lines = append(p.lines, "")
	}
	p.tight = false
}

// flush puts the words in lines.
func (p *page) flush() {
	list := strings.FieldsFunc(p.words.String(), func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' })
	p.words.Reset()
	if len(list) == 0 {
		return
	}
	p.gap()
	start := p.indent
	if p.mark != "" {
		start = strings.TrimSuffix(p.indent, strings.Repeat(" ", length(p.mark))) + p.mark
		p.mark = ""
	}
	line, size := start+list[0], length(start)+length(list[0])
	for _, w := range list[1:] {
		if n := length(w); size+1+n > p.width {
			p.lines = append(p.lines, line)
			line, size = p.indent+w, length(p.indent)+n
		} else {
			line += " " + w
			size += 1 + n
		}
	}
	p.lines = append(p.lines, line)
}

// length is the number of places that a text takes. A mark on a letter takes none.
func length(s string) (n int) {
	for _, r := range s {
		if !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
			n++
		}
	}
	return n
}

// words returns the text in a node as it is.
func words(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func value(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// hidden says that a reader does not see the element, or that it is only for a hand.
func hidden(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Template, atom.Svg, atom.Button, atom.Input, atom.Select, atom.Textarea:
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "hidden" || a.Key == "aria-hidden" && a.Val == "true" {
			return true
		}
	}
	return false
}

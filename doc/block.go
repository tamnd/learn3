package doc

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/tamnd/learn3/ref"
)

var kindDiv = ast.NewNodeKind("Div")

// div is a block between "::: kind" and ":::".
type div struct {
	ast.BaseBlock
	kind, title string
	ref         ref.Ref
	allowed     bool // false when the profile does not have the kind, and then only the content is shown
	start       int  // where the first line starts
	from, to    int  // the content
	end         int  // where the last line ends, for a closed block
	closed      bool
}

func (n *div) Kind() ast.NodeKind { return kindDiv }
func (n *div) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Kind": n.kind}, nil)
}

type divs struct{}

const maxDepth = 6

func (divs) Trigger() []byte { return []byte{':'} }

func (divs) Open(_ ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	at := pc.BlockOffset()
	if at < 0 || !bytes.HasPrefix(line[at:], []byte(":::")) {
		return nil, parser.NoChildren
	}
	rest := strings.TrimSpace(strings.TrimLeft(string(line[at:]), ":"))
	kind, title, _ := strings.Cut(rest, " ")
	if kind == "" || strings.ContainsFunc(kind, func(c rune) bool { return c < 'a' || c > 'z' }) {
		return nil, parser.NoChildren
	}
	d := documentOf(pc)
	depth := 0
	for _, b := range pc.OpenedBlocks() {
		if b.Node.Kind() == kindDiv {
			depth++
		}
	}
	start := seg.Start - seg.Padding + at
	if depth >= maxDepth {
		d.problem(start, "This block is too deep inside other blocks.")
		return nil, parser.NoChildren
	}
	n := &div{kind: kind, title: strings.TrimSpace(title), start: start, from: seg.Stop, to: len(d.source)}
	n.allowed = slices.Contains(d.profile.Blocks, kind)
	switch {
	case !n.allowed:
		d.problem(start, "A block of the kind "+kind+" has no meaning here.")
	case kind == "spoiler" && n.title != "":
		var ok bool
		if n.ref, ok = Label(strings.TrimPrefix(n.title, "@"), d.profile.Subject); !ok {
			d.problem(start, "Write the label of the exercise after spoiler, as in ::: spoiler exr:rank-of-sum.")
		}
	}
	r.AdvanceToEOL()
	return n, parser.HasChildren
}

func (divs) Continue(node ast.Node, r text.Reader, pc parser.Context) parser.State {
	n := node.(*div)
	line, seg := r.PeekLine()
	s := bytes.TrimSpace(line)
	if len(s) < 3 || len(bytes.Trim(s, ":")) > 0 {
		return parser.Continue | parser.HasChildren
	}
	// The end belongs to the last open block, and in code or in a formula it is not an end.
	open := pc.OpenedBlocks()
	for i := len(open) - 1; i >= 0 && open[i].Node != node; i-- {
		switch open[i].Node.Kind() {
		case kindDiv, kindMathBlock, ast.KindFencedCodeBlock:
			return parser.Continue | parser.HasChildren
		}
	}
	n.closed = true
	n.to, n.end = seg.Start, seg.Stop
	r.AdvanceToEOL()
	return parser.Close
}

func (divs) Close(node ast.Node, r text.Reader, pc parser.Context) {
	if n := node.(*div); !n.closed {
		_, seg := r.Position()
		n.to = min(seg.Start, len(r.Source()))
		documentOf(pc).problem(n.start, "This block has no end. Write ::: on a line after it.")
	}
}

func (divs) CanInterruptParagraph() bool { return true }
func (divs) CanAcceptIndentedLine() bool { return false }

// underlined reads a heading that has a line of "-" or "=" under it. In a card, that line is between the question and the answer.
type underlined struct{ parser.BlockParser }

func (u underlined) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	if d, ok := parent.(*div); ok && d.kind == "card" {
		return nil, parser.NoChildren
	}
	return u.BlockParser.Open(parent, r, pc)
}

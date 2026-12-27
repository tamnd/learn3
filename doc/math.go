package doc

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	kindMath      = ast.NewNodeKind("Math")
	kindMathBlock = ast.NewNodeKind("MathBlock")
)

// mathNode is a formula in a line of text.
type mathNode struct {
	ast.BaseInline
	tex     string
	display bool
	pos     int // where the TeX starts
}

func (n *mathNode) Kind() ast.NodeKind { return kindMath }
func (n *mathNode) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"TeX": n.tex}, nil)
}

// dollars reads $x$ and $$x$$ in a line of text.
type dollars struct{}

func (dollars) Trigger() []byte { return []byte{'$'} }

var noEnd = [3]parser.ContextKey{1: parser.NewContextKey(), 2: parser.NewContextKey()}

func (dollars) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	width := 1
	if len(line) > 1 && line[1] == '$' {
		width = 2
	}
	if width == 1 && (len(line) < 2 || util.IsSpace(line[1])) {
		return nil
	}
	// After a search that found no end, a later "$" of the same width in this block has no end either.
	if stop, ok := pc.Get(noEnd[width]).(int); ok && seg.Start < stop {
		if width == 1 {
			return nil
		}
		return literal(block, seg, width)
	}
	l, pos := block.Position()
	block.Advance(width)
	var tex strings.Builder
	last := seg.Stop
	for {
		line, s := block.PeekLine()
		if line == nil {
			break
		}
		last = s.Stop
		for i := 0; i < len(line); i++ {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] != '$' {
				continue
			}
			if width == 1 {
				if i == 0 && tex.Len() == 0 || util.IsSpace(before(line, i)) || i+1 < len(line) && util.IsNumeric(line[i+1]) {
					continue
				}
			} else if i+1 >= len(line) || line[i+1] != '$' {
				continue
			}
			tex.Write(line[:i])
			block.Advance(i + width)
			return &mathNode{tex: tex.String(), display: width == 2, pos: seg.Start + width}
		}
		tex.Write(line)
		block.AdvanceLine()
	}
	block.SetPosition(l, pos)
	pc.Set(noEnd[width], last)
	if width == 2 {
		documentOf(pc).problem(seg.Start, "This formula has no end. Write $$ after it.")
		return literal(block, seg, width)
	}
	return nil
}

func before(line []byte, i int) byte {
	if i == 0 {
		return ' '
	}
	return line[i-1]
}

func literal(block text.Reader, seg text.Segment, width int) ast.Node {
	block.Advance(width)
	return ast.NewTextSegment(seg.WithStop(seg.Start + width))
}

func documentOf(pc parser.Context) *Doc { return pc.Get(docKey).(*Doc) }

// mathBlock is a formula on lines of its own.
type mathBlock struct {
	ast.BaseBlock
	pos    int
	tail   string // what follows the end on the same line, as a full stop
	closed bool
}

func (n *mathBlock) Kind() ast.NodeKind         { return kindMathBlock }
func (n *mathBlock) IsRaw() bool                { return true }
func (n *mathBlock) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

func (n *mathBlock) tex(src []byte) string {
	var b strings.Builder
	writeLines(&b, n, src)
	return b.String()
}

type mathBlocks struct{}

var twoDollars = []byte("$$")

func (mathBlocks) Trigger() []byte { return []byte{'$'} }

func (mathBlocks) Open(_ ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	at := pc.BlockOffset()
	if at < 0 || !bytes.HasPrefix(line[at:], twoDollars) {
		return nil, parser.NoChildren
	}
	from := at + 2
	n := &mathBlock{pos: seg.Start - seg.Padding + from}
	if end := bytes.Index(line[from:], twoDollars); end >= 0 {
		if !util.IsBlank(line[from+end+2:]) {
			return nil, parser.NoChildren
		}
		n.closed = true
		n.Lines().Append(text.NewSegment(n.pos, n.pos+end))
		r.AdvanceToEOL()
		return n, parser.NoChildren
	}
	if !bytes.Contains(r.Source()[seg.Stop:], twoDollars) {
		return nil, parser.NoChildren
	}
	n.Lines().Append(text.NewSegment(n.pos, seg.Stop))
	r.AdvanceToEOL()
	return n, parser.NoChildren
}

func (mathBlocks) Continue(node ast.Node, r text.Reader, _ parser.Context) parser.State {
	n := node.(*mathBlock)
	if n.closed {
		return parser.Close
	}
	line, seg := r.PeekLine()
	end := bytes.Index(line, twoDollars)
	if end < 0 {
		n.Lines().Append(seg)
		r.AdvanceToEOL()
		return parser.Continue | parser.NoChildren
	}
	n.closed = true
	n.Lines().Append(seg.WithStop(seg.Start - seg.Padding + end))
	n.tail = strings.TrimSpace(string(line[end+2:]))
	r.AdvanceToEOL()
	return parser.Close
}

func (mathBlocks) Close(node ast.Node, _ text.Reader, pc parser.Context) {
	if n := node.(*mathBlock); !n.closed {
		documentOf(pc).problem(n.pos-2, "This formula has no end. Write $$ after it.")
	}
}

func (mathBlocks) CanInterruptParagraph() bool { return true }
func (mathBlocks) CanAcceptIndentedLine() bool { return false }

func tooLong(tex string) bool {
	return len(tex) > MaxFormula && utf8.RuneCountInString(tex) > MaxFormula
}

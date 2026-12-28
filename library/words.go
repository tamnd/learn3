package library

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Words returns the words of a text in one line, as the script of the reader makes them for a quote. A formula is its TeX between dollar signs, and a dollar sign or a backslash in the words has a backslash before it. So a quote is in the text when Words contains it.
func Words(text string) string {
	w := reading{}
	w.read(text)
	return strings.TrimRight(w.b.String(), " ")
}

// Sum returns a short word for what some texts say. It is the same in two editions when only numbers of theorems and of sections changed.
func Sum(texts ...string) string {
	h := sha256.New()
	for _, t := range texts {
		w := reading{sum: true}
		w.read(t)
		h.Write([]byte(w.b.String() + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

type reading struct {
	b     strings.Builder
	space bool // a space is at the end
	sum   bool
}

func (w *reading) read(text string) {
	nodes, err := html.ParseFragment(strings.NewReader(text), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		w.words(text) // a reader of a string has no errors
	}
	for _, n := range nodes {
		w.node(n)
	}
}

func (w *reading) words(s string) {
	for _, c := range s {
		switch {
		case unicode.IsSpace(c):
			if w.b.Len() > 0 && !w.space {
				w.b.WriteByte(' ')
				w.space = true
			}
			continue
		case c == '$' || c == '\\':
			w.b.WriteByte('\\')
		}
		w.b.WriteRune(c)
		w.space = false
	}
}

func (w *reading) node(n *html.Node) {
	switch {
	case n.Type == html.TextNode:
		w.words(n.Data)
		return
	case n.Type != html.ElementNode:
		return
	case n.Data == "math":
		w.b.WriteString("$" + oneFormula(tex(n)) + "$")
		w.space = false
		return
	case n.Data == "l3-item" || is(n, "more") || is(n, "answer"):
		return
	}
	if w.sum {
		switch {
		case is(n, "number"):
			return
		case is(n, "head"):
			// A head has the kind, the number and the title.
			w.words(strings.Map(func(c rune) rune {
				if c == '.' || unicode.IsDigit(c) {
					return -1
				}
				return c
			}, inner(n)))
			return
		case n.Data == "a":
			// The words of a link to a theorem have its number. The ones of a link to a concept are a part of the text.
			to := value(n, "href")
			w.words("[" + to + "]")
			if strings.HasPrefix(to, "/ref/") && !strings.HasPrefix(to, "/ref/concept:") || strings.HasPrefix(to, "#") {
				return
			}
		case n.Data == "img":
			w.words("[" + value(n, "src") + "]")
		}
	}
	for c := range n.ChildNodes() {
		w.node(c)
	}
}

// oneFormula keeps a formula in one piece. It can have words with a formula in them, and these get the other form of the signs.
func oneFormula(tex string) string {
	var b strings.Builder
	inside := false
	for i := 0; i < len(tex); i++ {
		switch {
		case tex[i] == '\\' && i+1 < len(tex):
			b.WriteByte(tex[i])
			i++
			b.WriteByte(tex[i])
		case tex[i] == '$':
			if inside = !inside; inside {
				b.WriteString(`\(`)
			} else {
				b.WriteString(`\)`)
			}
		default:
			b.WriteByte(tex[i])
		}
	}
	return b.String()
}

// tex returns the source of a formula.
func tex(n *html.Node) string {
	for x := range n.Descendants() {
		if x.Type == html.ElementNode && x.Data == "annotation" {
			n = x
			break
		}
	}
	return strings.Join(strings.Fields(inner(n)), " ")
}

func inner(n *html.Node) string {
	var b strings.Builder
	for x := range n.Descendants() {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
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

func is(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(value(n, "class")), class)
}

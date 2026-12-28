package doc

import (
	"strings"

	"github.com/yuin/goldmark/ast"
)

// stepMark stands before each step in the HTML of a proof. Nobody can write it in a text, because the HTML of a text has "&lt;" for each "<".
const stepMark = "<!--step-->"

// RenderSteps makes HTML as Render does, with a mark before each step of a proof. Steps divides it there.
//
// Each paragraph is a step, and so is each item of a list with numbers. A formula on lines of its own belongs to the step before it, and a heading belongs to the step after it.
func (r *Renderer) RenderSteps(d *Doc) (string, []Problem) {
	w := &writer{r: r, d: d, headings: d.Headings()}
	steps, heading := 0, false // heading says that a step has only a heading until now
	begin := func() {
		if !heading {
			w.raw(stepMark)
			steps++
		}
		heading = false
	}
	for n := d.root.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.LinkReferenceDefinition:
			continue
		case *ast.Heading:
			begin()
			heading = true
		case *mathBlock, *ast.ThematicBreak:
			if steps == 0 {
				begin()
			}
			heading = false
		case *ast.List:
			if n.IsOrdered() {
				at := n.Start
				for item := n.FirstChild(); item != nil; item = item.NextSibling() {
					begin()
					w.raw(`<ol start="`, itoa(at), "\">\n")
					w.node(item)
					w.raw("</ol>\n")
					at++
				}
				continue
			}
			begin()
		default:
			begin()
		}
		w.node(n)
	}
	return w.b.String(), d.problems(w.at)
}

// Steps returns the HTML of each step of a text that RenderSteps made. The parts together are the HTML without the marks.
func Steps(html string) []string {
	parts := strings.Split(html, stepMark)
	return parts[1:]
}

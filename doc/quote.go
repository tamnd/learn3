package doc

import (
	"html"
	"strings"
)

// Quote makes HTML from a quote, the words that a person selected on a page. Its formulas are between dollar signs, and a dollar sign or a backslash in the words has a backslash before it.
func (r *Renderer) Quote(q string) string {
	var b, part strings.Builder
	formula := false
	flush := func() {
		tex := strings.TrimSpace(part.String())
		switch {
		case !formula:
			b.WriteString(html.EscapeString(part.String()))
		case tex != "":
			out, err := "", error(nil)
			if r.Math != nil {
				out, err = r.Math.MathML(tex, false)
			}
			if out == "" || err != nil {
				out = `<code class="tex">` + html.EscapeString(tex) + "</code>"
			}
			b.WriteString(out)
		}
		part.Reset()
	}
	for i := 0; i < len(q); i++ {
		switch {
		case q[i] == '$':
			flush()
			formula = !formula
			continue
		case q[i] == '\\' && i+1 < len(q):
			if formula {
				part.WriteByte(q[i])
			}
			i++
		}
		part.WriteByte(q[i])
	}
	flush()
	return b.String()
}

// Unquote makes Markdown from a quote. Its formulas stay, and its other signs have no meaning.
func Unquote(q string) string {
	var b strings.Builder
	formula := false
	for i := 0; i < len(q); i++ {
		switch {
		case q[i] == '$':
			formula = !formula
		case q[i] == '\\' && i+1 < len(q):
			b.WriteByte(q[i])
			i++
		case !formula && (strings.IndexByte("*_[]<>#`~|@&", q[i]) >= 0 || b.Len() == 0 && strings.IndexByte("-+:=", q[i]) >= 0):
			b.WriteByte('\\')
		}
		b.WriteByte(q[i])
	}
	return b.String()
}

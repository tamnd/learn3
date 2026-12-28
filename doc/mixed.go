package doc

import (
	"iter"
	"strings"
)

// hiddenText stands in a text without marks for what is in a spoiler.
const hiddenText = "(hidden)\n"

// Mixed makes a text without marks that still has its formulas, as "The rank of $A$". A search needs both. A dollar sign and a backslash of the text have a backslash before them, so Parts can tell a formula from a price.
type Mixed struct{ b strings.Builder }

var escapeMixed = strings.NewReplacer(`\`, `\\`, `$`, `\$`)

// Text adds words.
func (m *Mixed) Text(s string) { _, _ = escapeMixed.WriteString(&m.b, s) }

// Formula adds the TeX of a formula.
func (m *Mixed) Formula(tex string) {
	tex = strings.TrimSpace(tex)
	if tex == "" {
		return
	}
	m.b.WriteByte('$')
	// Parts reads a backslash with the sign behind it. A dollar sign alone would end the formula, and a backslash at the end would hide its end.
	for i := 0; i < len(tex); i++ {
		switch {
		case tex[i] == '\\' && i+1 < len(tex):
			m.b.WriteString(tex[i : i+2])
			i++
		case tex[i] == '\\':
			m.b.WriteString(`\ `)
		case tex[i] == '$':
			m.b.WriteString(`\$`)
		default:
			m.b.WriteByte(tex[i])
		}
	}
	m.b.WriteByte('$')
}

// String returns the text, with one line for each paragraph.
func (m *Mixed) String() string {
	var b strings.Builder
	for line := range strings.SplitSeq(m.b.String(), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(line)
		}
	}
	return b.String()
}

// Parts gives the parts of a text that Mixed made: words, or the TeX of a formula when the second value is true.
func Parts(mixed string) iter.Seq2[string, bool] {
	return func(yield func(string, bool) bool) {
		var b strings.Builder
		formula := false
		for i := 0; i < len(mixed); i++ {
			switch c := mixed[i]; {
			case c == '\\' && i+1 < len(mixed):
				i++
				if formula {
					b.WriteByte(c)
				}
				b.WriteByte(mixed[i])
			case c == '$':
				if b.Len() > 0 && !yield(b.String(), formula) {
					return
				}
				b.Reset()
				formula = !formula
			default:
				b.WriteByte(c)
			}
		}
		if b.Len() > 0 {
			yield(b.String(), formula)
		}
	}
}

// Mixed returns the text without marks and with its formulas, for a search. What is in a spoiler is left out.
func (d *Doc) Mixed() string {
	var m Mixed
	d.words(d.root, func(s string) bool {
		if s == hiddenText {
			s = "\n"
		}
		m.Text(s)
		return true
	}, func(tex string) bool {
		m.Formula(tex)
		return true
	})
	return m.String()
}

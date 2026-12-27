package doc

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var leanWords = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(`abbrev attribute axiom by calc case class def deriving do else end example exists export extends finally for fun have if import in inductive infix infixl infixr instance let macro match mutual namespace noncomputable notation obtain open partial postfix prefix private protected public rcases return section set_option show structure suffices syntax termination_by then theorem lemma universe unsafe using variable where with sorry`) {
		m[w] = true
	}
	return m
}()

// lean writes Lean code with a class for keywords, comments, text and numbers. The code is not checked.
func (w *writer) lean(s string) {
	span := func(class string, n int) {
		w.raw(`<span class="`, class, `">`)
		w.text(s[:n])
		w.raw("</span>")
		s = s[n:]
	}
	for s != "" {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case strings.HasPrefix(s, "--"):
			n := strings.IndexByte(s, '\n')
			if n < 0 {
				n = len(s)
			}
			span("c", n)
		case strings.HasPrefix(s, "/-"):
			span("c", commentEnd(s))
		case r == '"':
			n := 1
			for n < len(s) && s[n] != '"' {
				if s[n] == '\\' {
					n++
				}
				n++
			}
			span("s", min(n+1, len(s)))
		case unicode.IsDigit(r):
			span("n", runLength(s, func(r rune) bool { return unicode.IsDigit(r) || r == '.' }))
		case unicode.IsLetter(r) || r == '_':
			n := runLength(s, func(r rune) bool {
				return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r) || strings.ContainsRune("_.'!?", r)
			})
			if leanWords[s[:n]] {
				span("k", n)
			} else {
				w.text(s[:n])
				s = s[n:]
			}
		default:
			w.text(s[:size])
			s = s[size:]
		}
	}
}

func runLength(s string, ok func(rune) bool) int {
	for i, r := range s {
		if !ok(r) {
			return i
		}
	}
	return len(s)
}

// commentEnd finds the end of a block comment. Such comments can be inside each other.
func commentEnd(s string) int {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch s[i : i+2] {
		case "/-":
			depth++
			i++
		case "-/":
			depth--
			i++
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(s)
}

package doc

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
)

// Start makes HTML from the first words of a text, in one line, for a list. It has formulas, but no links and no other marks. It has at most this number of characters: a formula that does not fit ends it.
//
// Headings are not in it, and it ends before a formula on its own line, because these have no place in running words. A text that has only headings starts with them.
func (r *Renderer) Start(d *Doc, most int) string {
	s := starter{left: most}
	formula := func(tex string) bool {
		w := writer{r: r, d: d}
		w.math(tex, false, 0)
		return s.put(w.b.String(), letters(w.b.String()))
	}
	for n := d.root.FirstChild(); n != nil && !s.full; n = n.NextSibling() {
		_, heading := n.(*ast.Heading)
		_, display := n.(*mathBlock)
		if (heading || display) && s.b.Len() > 0 {
			// After a whole sentence, nothing looks cut.
			if !strings.HasSuffix(s.b.String(), ".") {
				s.b.WriteString("…")
			}
			return s.b.String()
		}
		if !heading {
			d.words(n, s.text, formula)
		}
	}
	if s.b.Len() == 0 && !s.full {
		d.words(d.root, s.text, formula)
	}
	if s.full {
		s.b.WriteString("…")
	}
	return s.b.String()
}

type starter struct {
	b    strings.Builder
	left int
	gap  bool // there is a space before the next word
	full bool
}

func (s *starter) text(t string) bool {
	for t != "" {
		word := strings.TrimLeftFunc(t, unicode.IsSpace)
		s.gap = s.gap || len(word) < len(t)
		if word == "" {
			return true
		}
		if end := strings.IndexFunc(word, unicode.IsSpace); end >= 0 {
			word, t = word[:end], word[end:]
		} else {
			t = ""
		}
		n := utf8.RuneCountInString(word)
		if s.b.Len() == 0 && n > s.left {
			word, n = string([]rune(word)[:s.left]), s.left
			t = " …" // there is more, and no place for it
		}
		if !s.put(html.EscapeString(word), n) {
			return false
		}
	}
	return true
}

// put adds a word or a formula with this number of characters. It returns false when there is no place for it.
func (s *starter) put(out string, n int) bool {
	space := ""
	if s.gap && s.b.Len() > 0 {
		space = " "
		n++
	}
	if n > s.left {
		s.full = true
		return false
	}
	s.b.WriteString(space + out)
	s.left -= n
	s.gap = false
	return true
}

var (
	mathSource = regexp.MustCompile(`<annotation[^>]*>[^<]*</annotation>`)
	anyTag     = regexp.MustCompile(`<[^>]*>`)
)

// letters is the number of characters that a formula shows.
func letters(out string) int {
	return utf8.RuneCountInString(html.UnescapeString(anyTag.ReplaceAllString(mathSource.ReplaceAllString(out, ""), "")))
}

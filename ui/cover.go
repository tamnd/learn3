package ui

import (
	"fmt"
	"html/template"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/cover"
)

// Cover is the front of a book or of another work. A page shows it with {{template "cover" .}}, mostly inside a link, and the title is a text of the page.
type Cover struct {
	cover.Look
	Title template.HTML
	Plain string // the title without HTML
	Part  int    // how much of it the person read, from 0 to 100
}

// lineOf is the number of letters that a line of a cover has room for.
const lineOf = 13

// Long says that the title needs smaller letters, because it would take more than two lines or because a word is as wide as a line.
func (c Cover) Long() bool {
	lines, used := 0, lineOf
	for word := range strings.FieldsSeq(c.Plain) {
		n := utf8.RuneCountInString(word)
		if n >= lineOf-1 {
			return true
		}
		if used += 1 + n; used > lineOf {
			lines, used = lines+1, n
		}
	}
	return lines > 2
}

// Percent returns the part for a cover. A work that a person began shows at least a small part, and only a work that they finished has 100.
func Percent(done, all int) int {
	switch {
	case done <= 0 || all <= 0:
		return 0
	case done >= all:
		return 100
	}
	return min(max(100*done/all, 4), 99)
}

// manyTiles is the number of sections from which the tiles are small.
const manyTiles = 200

// tiles draws one small square for each section of a book. A state is a digit: 0 for nothing, 1 for a section that the person read, 2 for one that they practised and 3 for one that they know. The letter n is the section to go on with. A screen reader hears one sentence.
func (w *words) tiles(states string) (template.HTML, error) {
	if states == "" {
		return "", nil
	}
	var b strings.Builder
	count := map[rune]int{}
	for _, s := range states {
		if !strings.ContainsRune("0123n", s) {
			return "", fmt.Errorf("ui: there is no tile %q", s)
		}
		count[s]++
		b.WriteString(`<i class="t` + string(s) + `"></i>`)
	}
	all, err := w.say("tiles", len(states))
	if err != nil {
		return "", err
	}
	label := fmt.Sprint(all)
	sep := ": "
	for _, x := range []struct {
		state rune
		word  string
	}{{'3', "tiles_known"}, {'2', "tiles_practised"}, {'1', "tiles_read"}} {
		if n := count[x.state]; n > 0 {
			text, err := w.say(x.word, n)
			if err != nil {
				return "", err
			}
			label += sep + fmt.Sprint(text)
			sep = ", "
		}
	}
	class := "tiles"
	if len(states) > manyTiles {
		class += " many"
	}
	return template.HTML(`<span class="` + class + `" role="img" aria-label="` + template.HTMLEscapeString(label) + `">` + b.String() + `</span>`), nil //nolint:gosec // the label is escaped, and the states are known letters
}

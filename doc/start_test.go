package doc

import (
	"strings"
	"testing"
)

type letterMath struct{}

func (letterMath) MathML(tex string, _ bool) (string, error) {
	return "<math><mi>" + tex + "</mi><annotation>" + strings.Repeat("long", 50) + "</annotation></math>", nil
}

func TestStart(t *testing.T) {
	x := func(tex string) string {
		m, _ := letterMath{}.MathML(tex, false)
		return m
	}
	for _, c := range []struct {
		name, text, want string
		most             int
	}{
		{"empty", "", "", 20},
		{"marks go away", "# One\n\nTwo **three**\nfour, [five](https://example.org) & [[six]].", "Two three four, five &amp; six.", 40},
		{"a word that does not fit", "one two three", "one two…", 9},
		{"the exact length", "one two", "one two", 7},
		{"a formula counts its letters", "Let $x$-axis and\n\n$y$\n\nend", "Let " + x("x") + "-axis and " + x("y") + " end", 21},
		{"it ends before a heading", "One.\n\n## Two\n\nThree.", "One.", 40},
		{"it ends before a formula on its own line", "Look at\n\n$$y$$\n\nend", "Look at…", 40},
		{"a formula on its own line comes first", "$$y$$\n\nend", x("y") + " end", 40},
		{"only a heading", "# One", "One", 40},
		{"a formula that does not fit", "Let $xyz$ be", "Let…", 6},
		{"only a long formula", "$xyz$", "…", 2},
		{"one long word", "abcdefgh", "abcd…", 4},
		{"no tags from people", "<b>x</b> `<i>`", "&lt;b&gt;x&lt;/b&gt; &lt;i&gt;", 40},
		{"a spoiler stays closed", "::: spoiler\nsecret\n:::\n", "(hidden)", 40},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, _ := Parse(c.text, Note)
			if got := (&Renderer{Math: letterMath{}}).Start(d, c.most); got != c.want {
				t.Errorf("the start is\n%q, want\n%q", got, c.want)
			}
		})
	}
}

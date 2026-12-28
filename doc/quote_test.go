package doc_test

import (
	"testing"

	"github.com/tamnd/learn3/doc"
)

// A quote is safe HTML, also when it is not one that the script made.
func TestQuote(t *testing.T) {
	r := &doc.Renderer{}
	for quote, want := range map[string]string{
		"a < b":               "a &lt; b",
		"$x < 1$ and more":    `<code class="tex">x &lt; 1</code> and more`,
		`5\$ and \\ and $\$$`: `5$ and \ and <code class="tex">\$</code>`,
		"<b>$$</b>":           "&lt;b&gt;&lt;/b&gt;",
		"a $x":                `a <code class="tex">x</code>`,
		`a\`:                  `a\`,
	} {
		if got := r.Quote(quote); got != want {
			t.Errorf("%q gives %q, want %q", quote, got, want)
		}
	}
}

func TestUnquote(t *testing.T) {
	for in, want := range map[string]string{
		"a_b $a_b$ *c* [d]": `a\_b $a_b$ \*c\* \[d\]`,
		`costs \$5 and \\`:  `costs \$5 and \\`,
		"- not a list":      `\- not a list`,
	} {
		if got := doc.Unquote(in); got != want {
			t.Errorf("%q gives %q", in, got)
		}
	}
}

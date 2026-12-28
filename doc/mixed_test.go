package doc

import (
	"strings"
	"testing"
)

func TestMixed(t *testing.T) {
	for text, want := range map[string]string{
		"The **rank** of $A$ is $\\dim V$.":                  `The rank of $A$ is $\dim V$.`,
		"It costs \\$5.\n\n$$\nx = 1\n$$\n\nThen stop.":      "It costs \\$5.\n$x = 1$\nThen stop.",
		"## Kernel\n\nSee [[rank]] and `a\\b`.":              "Kernel\nSee rank and a\\\\b.",
		"One.\n\n::: spoiler\nThe answer is 7.\n:::\n\nTwo.": "One.\nTwo.",
	} {
		d, _ := Parse(text, Page.In("math"))
		if got := d.Mixed(); got != want {
			t.Errorf("%q\ngot  %q\nwant %q", text, got, want)
		}
	}
}

func TestParts(t *testing.T) {
	type part struct {
		text    string
		formula bool
	}
	for _, list := range [][]part{
		{{"The rank of ", false}, {`\ker f`, true}, {" is $5", false}},
		{{`a\\b`, true}, {`c\`, false}},
		{{`C:\`, false}, {"x", true}},
		{{`\text{\$5}`, true}},
	} {
		var m Mixed
		for _, p := range list {
			if p.formula {
				m.Formula(p.text)
			} else {
				m.Text(p.text)
			}
		}
		i := 0
		for text, formula := range Parts(m.b.String()) {
			if i >= len(list) || list[i] != (part{text, formula}) {
				t.Errorf("%q: part %d is %q, %v", m.b.String(), i, text, formula)
			}
			i++
		}
		if i != len(list) {
			t.Errorf("%q has %d parts, want %d", m.b.String(), i, len(list))
		}
	}
	// A formula cannot break the text behind it.
	for _, tex := range []string{`x\`, `a$b`, `\\`, `\$`} {
		var m Mixed
		m.Formula(tex)
		m.Text(" end")
		var last string
		n := 0
		for text := range Parts(m.String()) {
			last = text
			n++
		}
		if n != 2 || strings.TrimSpace(last) != "end" {
			t.Errorf("the formula %q gives %q", tex, m.String())
		}
	}
}

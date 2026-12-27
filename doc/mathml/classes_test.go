package mathml

import (
	"regexp"
	"strings"
	"testing"

	"github.com/polestorm/gomathgo/formula"

	"github.com/tamnd/learn3/doc/mathml/mathfont"
)

// Each formula here makes the library write an inline style. No style may stay, no declaration may be unknown, and each class needs a rule.
func TestAFormulaHasNoInlineStyle(t *testing.T) {
	m, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	css := mathfont.CSS("x")
	used := map[string]bool{}
	class := regexp.MustCompile(`class="([^"]*)"`)
	for tex, want := range map[string]string{
		`\begin{aligned} a &= b \\ c &= d \end{aligned}`:                                                `<mtd columnalign="right" class="tex-right tex-close-right">`,
		`\begin{align} a &= b & c &= d \end{align}`:                                                     `class="tex-left tex-close-left"`,
		`\begin{alignat}{2} a &= b & c &= d \end{alignat}`:                                              `class="tex-right tex-close-left tex-close-right"`,
		`\begin{cases} 1 & x > 0 \\ 0 & x \le 0 \end{cases}`:                                            `class="tex-left`,
		`\left[\begin{array}{|rl|r|} \hline 1 & 2 & 3 \\ \hline 4 & 5 & 6 \\ \hline \end{array}\right]`: `class="tex-right tex-line-left tex-line-top tex-line-bottom"`,
		`\boxed{x}`:         `<mrow class="tex-box">`,
		`\overline{AB}`:     ``,
		`\cancel{x}`:        `<mrow class="tex-cancel">`,
		`a\!b`:              `<mspace class="tex-back-3"/>`,
		`a\negmedspace b`:   `<mspace class="tex-back-4"/>`,
		`a\negthickspace b`: `<mspace class="tex-back-5"/>`,
	} {
		raw, err := formula.MathML(tex, formula.Options{Display: true})
		if err != nil {
			t.Errorf("%s: %v", tex, err)
			continue
		}
		for _, attr := range inline.FindAllStringSubmatch(string(raw), -1) {
			for d := range strings.SplitSeq(attr[1], ";") {
				if _, ok := classOf[d]; !ok {
					t.Errorf("%s: the library writes the unknown declaration %s", tex, d)
				}
			}
		}
		out, err := m.MathML(tex, true)
		if err != nil {
			t.Errorf("%s: %v", tex, err)
			continue
		}
		if strings.Contains(out, " style=\"") || !strings.Contains(out, want) {
			t.Errorf("%s: %s has no %s, or it has a style", tex, out, want)
		}
		for _, list := range class.FindAllStringSubmatch(out, -1) {
			for name := range strings.FieldsSeq(list[1]) {
				used[name] = true
				if !strings.Contains(css, "."+name+"{") {
					t.Errorf("%s: the class %s has no rule", tex, name)
				}
			}
		}
	}
	for _, name := range classOf {
		if name != "" && !used[name] {
			t.Errorf("no formula of this test has the class %s", name)
		}
	}
}

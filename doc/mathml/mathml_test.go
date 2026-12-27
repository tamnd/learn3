package mathml_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/mathml"
)

func TestMathML(t *testing.T) {
	m, err := mathml.New(map[string]string{`\rank`: `\operatorname{rank}`, `\R`: `\mathbb{R}`, `\loop`: `\loop\loop`, `\deg`: `\circ`})
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := mathml.New(nil)
	// A macro gives the same formula as its LaTeX.
	for macro, tex := range map[string]string{
		`\rank A + 1`:                     `\operatorname{rank} A + 1`,
		`x^\R_\rank`:                      `x^{\mathbb{R}}_{\operatorname{rank}}`,
		`f:\R\to\R^n`:                     `f:\mathbb{R}\to\mathbb{R}^n`,
		`90^\deg C`:                       `90^{\circ} C`,
		`\frac\R2 + \hat\R`:               `\frac{\mathbb{R}}2 + \hat{\mathbb{R}}`,
		`\frac{a}\R`:                      `\frac{a}{\mathbb{R}}`,
		`\deg C`:                          `\circ C`,
		`\sum_{\substack{a\in\R \\ b}} x`: `\sum_{{\begin{smallmatrix}a\in\mathbb{R} \\ b\end{smallmatrix}}} x`,
		`\varprojlim_n A`:                 `\mathop{\underleftarrow{\lim}}_n A`,
		`\{x\} \\R`:                       `\{x\} \\R`,
	} {
		got, err := m.MathML(macro, false)
		want, werr := plain.MathML(tex, false)
		cut := func(s string) string { a, _, _ := strings.Cut(s, "<annotation"); return a }
		if (err == nil) != (werr == nil) || cut(got) != cut(want) {
			t.Errorf("%s gave\n%s %v\nwant\n%s %v", macro, got, err, want, werr)
		}
	}
	got, err := m.MathML(` a<b `, true)
	if err != nil || !strings.Contains(got, `<annotation encoding="application/x-tex">a&lt;b</annotation></semantics></math>`) || !strings.Contains(got, `display="block"`) {
		t.Errorf("got %s %v", got, err)
	}
}

func TestErrorsPointIntoTheSource(t *testing.T) {
	m, _ := mathml.New(map[string]string{`\R`: `\mathbb{R}`, `\loop`: `\loop\loop`})
	for _, c := range []struct {
		tex          string
		line, column int
	}{
		{`\R + \nothere`, 1, 6},
		{"\\R \\in\n é \\R^\\R \\nothere", 2, 10},
		{`a + \loop`, 1, 5},
		{`\substack{a\\ \nothere}`, 1, 15},
		{`\substack{a} \nothere`, 1, 14},
	} {
		_, err := m.MathML(c.tex, false)
		e, ok := errors.AsType[*doc.MathError](err)
		if !ok || e.Line != c.line || e.Column != c.column || e.Message == "" {
			t.Errorf("%s gave %+v, want line %d and column %d", c.tex, err, c.line, c.column)
		}
	}
}

func TestALargeBracketWithAnExponentIsInARow(t *testing.T) {
	m, _ := mathml.New(nil)
	for _, tex := range []string{`\Big(\frac{a}{b}\Big)^2`, `\big[x\big]_n`, `\Big|x\Big|_n^2`} {
		out, err := m.MathML(tex, true)
		if err != nil || !strings.Contains(out, "<mrow><mo stretchy=\"true\"") || !strings.Contains(out, "</mo></mrow>") {
			t.Errorf("%s gave %s, %v", tex, out, err)
		}
	}
	// With \left and \right the whole pair is the base, and it has a row already.
	out, err := m.MathML(`\left(\frac{a}{b}\right)^2`, true)
	if err != nil || !strings.Contains(out, "<msup><mrow><mo") {
		t.Errorf("a pair gave %s, %v", out, err)
	}
}

func TestDotsHaveTheHeightOfTheOperator(t *testing.T) {
	m, _ := mathml.New(nil)
	for tex, want := range map[string]string{
		`x_1 + \dots + x_n`:               "⋯",
		`U_1 \cup \dots\cup U_n`:          "⋯",
		`a_1 \le \dots \le a_n`:           "⋯",
		`n \cdot (n-1) \dots = n!`:        "⋯",
		`1, 2, \dots, n`:                  "…",
		`(1, 2, \dots)`:                   "…",
		`0.1415\dots`:                     "…",
		`\{1, \dots \}`:                   "…",
		`x_1 + \ldots + x_n`:              "…",
		`x_1 \dots x_n`:                   "…",
		`\lim \dots \left(\frac12\right)`: "…",
	} {
		out, err := m.MathML(tex, false)
		if err != nil || !strings.Contains(out, want+"</m") {
			t.Errorf("%s gave %s, %v", tex, out, err)
		}
		if !strings.Contains(out, `\dots`) && !strings.Contains(out, `\ldots`) {
			t.Errorf("%s lost its source: %s", tex, out)
		}
	}
}

func TestMacrosAreChecked(t *testing.T) {
	for name, tex := range map[string]string{"R": "x", `\R2`: "x", `\f`: "#1"} {
		if _, err := mathml.New(map[string]string{name: tex}); err == nil {
			t.Errorf("the macro %s for %s has no error", name, tex)
		}
	}
}

func FuzzMathML(f *testing.F) {
	f.Add(`\R^\R + \frac\R{2}`)
	f.Add("\\\n\\")
	m, _ := mathml.New(map[string]string{`\R`: `\mathbb{R}`})
	f.Fuzz(func(t *testing.T, tex string) {
		out, err := m.MathML(tex, false)
		if err == nil && (!strings.HasPrefix(out, "<math") || !strings.HasSuffix(out, "</math>")) {
			t.Errorf("%q gave %s", tex, out)
		}
	})
}

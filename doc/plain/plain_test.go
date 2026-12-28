package plain_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/doc/mathml"
	"github.com/tamnd/learn3/doc/plain"
)

func TestFormula(t *testing.T) {
	m, err := mathml.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ tex, want string }{
		{`x^2 + y_1^{n+1} = 0`, "x² + y₁ⁿ⁺¹ = 0"},
		{`-x < a \cdot b`, "−x < a ⋅ b"},
		{`\frac{1}{2}`, "1/2"},
		{`\frac{a+b}{2}x`, "((a + b)/2)x"},
		{`\sqrt{x+1} \sqrt{2}`, "√(x + 1)√2"},
		{`\sqrt[3]{x}`, "³√x"},
		{`\sum_{i=1}^{n} x_i^2`, "∑ᵢ₌₁ⁿ xᵢ²"},
		{`\int_0^\infty e^{-x}\,dx`, "∫₀^∞ e^(−x) dx"},
		{`\sin x + \cos(y)`, "sin x + cos(y)"},
		{`\lim_{x \to 0} f(x)`, "lim_(x→0) f(x)"},
		{`\bar{x} + \hat{y} + \vec{v}`, "x\u0304 + y\u0302 + v\u20d7"},
		{`\begin{pmatrix} 1 & 2 \\ 3 & 4 \end{pmatrix}`, "(1, 2; 3, 4)"},
		{`\binom{n}{k}`, "(n choose k)"},
		{`f'(x)`, "f′(x)"},
		{`x^\alpha y`, "x^α y"},
		{`x^{\alpha+1}y`, "x^(α+1)y"},
		{`(a+b)^2`, "(a + b)²"},
		{`\{1, \dots, n\}`, "{1, …, n}"},
		{`A^T A`, "AᵀA"},
		{`f\colon X \to Y`, "f: X → Y"},
		{`\|v\| \leq |x|`, "‖v‖ ≤ |x|"},
		{`x \text{ if } y`, "x if y"},
		{`\mathbf{v} \in \mathbb{R}^n`, "𝐯 ∈ ℝⁿ"},
		{`a := b`, "a := b"},
		{`\{x : x \mid 6\}`, "{x : x ∣ 6}"},
		{`\overline{AB}`, "A\u0305B\u0305"},
		{`\begin{cases} 1 & x > 0 \\ 0 & \text{else} \end{cases}`, "{1, x > 0; 0, else"},
		{`2\operatorname{rank} A`, "2 rank A"},
	} {
		text, err := m.MathML(c.tex, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := plain.Text("<p>"+text+"</p>", 200); got != c.want {
			t.Errorf("%s is %q, want %q", c.tex, got, c.want)
		}
	}
}

func TestText(t *testing.T) {
	m, err := mathml.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	math := func(tex string) string {
		out, err := m.MathML(tex, true)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	inline, err := m.MathML("x+1", false)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		html  string
		width int
		want  string
	}{
		"words":         {"<p>One <strong>two</strong> three\nfour five six</p><p>next</p>", 20, "One two three four\nfive six\n\nnext"},
		"accents":       {"<p>Độ dài của một vectơ</p>", 20, "Độ dài của một vectơ"},
		"decomposed":    {"<p>Đo\u0302\u0323 dài của một vectơ</p>", 20, "Đo\u0302\u0323 dài của một vectơ"},
		"list":          {"<p>Say:</p><ol><li><p>one</p><p>more</p></li><li>two two two two two</li></ol><p>end</p>", 20, "Say:\n\n1. one\n\n   more\n2. two two two two\n   two\n\nend"},
		"in a list":     {"<ul><li>a<ul><li>b</li><li>c</li></ul></li><li>d</li></ul>", 30, "• a\n\n  • b\n  • c\n• d"},
		"start":         {`<ol start="9"><li>a</li><li>b</li></ol>`, 30, "9. a\n10. b"},
		"code":          {"<pre><code>a  b\n  c\n</code></pre>", 30, "    a  b\n      c"},
		"table":         {"<table><thead><tr><th>n</th><th>name</th></tr></thead><tbody><tr><td>10</td><td>ten</td></tr></tbody></table>", 30, "n   name\n10  ten"},
		"line end":      {"<p>a<br>b</p>", 30, "a\nb"},
		"hidden":        {`<p>a<span hidden>b</span><button>c</button><svg><path/></svg></p><script>d</script>`, 30, "a"},
		"short formula": {"<p>The numbers are " + inline + "</p>", 20, "The numbers are\nx + 1"},
		"display":       {"<p>So" + math("x=1") + "holds.</p>", 30, "So\n\n    x = 1\n\nholds."},
		"aligned":       {"<p>" + math(`\begin{aligned} x &= 1 \\ y &= 2 + 3 \end{aligned}`) + "</p>", 30, "    x = 1\n    y = 2 + 3"},
		"escapes":       {"<p>a\x1b[31mred\u202eb</p>", 30, "a[31mredb"},
		"empty":         {"", 30, ""},
		"nothing":       {"<p> </p><ul></ul><ul><li></li></ul>", 30, ""},
	} {
		if got := plain.Text(c.html, c.width); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

func FuzzText(f *testing.F) {
	f.Add("<ul><li><math><msup><mi>x</mi></msup><mfrac></mfrac><mmultiscripts><mi>x</mi><mprescripts/></mmultiscripts></math>")
	f.Add(`<table><tr><td><table><tr><td>a`)
	f.Fuzz(func(t *testing.T, s string) {
		if out := plain.Text(s, 40); strings.ContainsAny(out, "\x1b\r\x07") {
			t.Errorf("%q has a control character: %q", s, out)
		}
	})
}

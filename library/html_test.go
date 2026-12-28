package library

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fake struct{}

func (fake) MathML(tex string, display bool) (string, error) {
	if strings.Contains(tex, `\bad`) {
		return "", errors.New("bad")
	}
	if display {
		return "<math display>" + tex + "</math>", nil
	}
	return "<math>" + tex + "</math>", nil
}

func TestRender(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<p>a &lt; b</p>", "<p>a &lt; b</p>"},
		{"<p>Let <l3-math>x</l3-math> be</p>", "<p>Let <math>x</math> be</p>"},
		{"<l3-math>\\bad &lt; 1</l3-math>", `<code class="tex">\bad &lt; 1</code>`},
		{"<l3-math display>x</l3-math>", `<span class="display"><math display>x</math></span>`},
		{
			`<l3-math display id="eq:one" data-number="5.3">x</l3-math>`,
			`<span class="display" id="eq:one"><math display>x</math><span class="number">(5.3)</span><l3-item>eq:one</l3-item></span>`,
		},
		{
			`<div data-kind="theorem" id="thm:a"><p><span class="head">Theorem 1.</span> Yes.</p></div>`,
			`<div class="block" data-kind="theorem" id="thm:a"><p><span class="head">Theorem 1.</span><l3-item>thm:a</l3-item> Yes.</p></div>`,
		},
		{`<div data-kind="theorem" id="thm:a"><p>Yes.</p></div>`, `<div class="block" data-kind="theorem" id="thm:a"><p>Yes.</p><l3-item>thm:a</l3-item></div>`},
		{
			`<div data-kind="proof"><p><span class="head">Proof.</span> No. <span class="qed">∎</span></p></div>`,
			`<div class="block" data-kind="proof"><p><span class="head">Proof.</span> No. <span class="qed">∎</span></p></div>`,
		},
		{
			`<figure data-kind="figure" id="fig:a"><img src="figures/5fcdd66e53837497.svg" alt="A &quot;line&quot;" width="24" height="16"><figcaption>One</figcaption></figure>`,
			`<figure class="block" data-kind="figure" id="fig:a"><img src="/math/figures/5fcdd66e53837497.svg" alt="A &#34;line&#34;" width="24" height="16" loading="lazy"><figcaption>One</figcaption><l3-item>fig:a</l3-item></figure>`,
		},
		{`<table><thead><tr><th class="left">A</th></tr></thead></table>`, `<div class="table"><table><thead><tr><th class="left">A</th></tr></thead></table></div>`},
		{`<div class="line" data-number="2" data-depth="1">go <span class="note">on</span></div>`, `<div class="line" data-depth="1" data-number="2">go <span class="note">on</span></div>`},
		{`<p><a href="thm:b">b</a></p>`, `<p><a href="/ref/stmt:math/thm:b">b</a></p>`},
		{`<p><a href="sec:b">b</a></p>`, `<p><a href="/ref/section:math/sec:b">b</a></p>`},
		{`<p id="step-2"><a href="#step-2">b</a></p>`, `<p id="step-2"><a href="#step-2">b</a></p>`},
		{`<p><a href="concept:rank">b</a></p>`, `<p><a class="concept" href="/ref/concept:math/rank">b</a></p>`},
		{`<p><a href="/A1/02-systems/works#hart2011">b</a></p>`, `<p><a href="/math/A1/02-systems/works#hart2011">b</a></p>`},
		{`<p><a href="https://example.org/?a=1&amp;b">b</a></p>`, `<p><a href="https://example.org/?a=1&amp;b" rel="noopener">b</a></p>`},
		{`<ol start="3" type="a"><li>x<br>y</li></ol>`, `<ol start="3" type="a"><li>x<br>y</li></ol>`},
		// What the format does not allow is not there.
		{`<p onclick="x()">a<script>alert(1)</script></p>`, "<p>aalert(1)</p>"},
		{`<p><a href="javascript:x()">a</a></p>`, "<p>a</p>"},
	} {
		if got := render(fake{}, "math", c.in); got != c.want {
			t.Errorf("%s\ngives %s\n  not %s", c.in, got, c.want)
		}
	}
	// A link to an item in the same text needs no other page.
	got := render(nil, "math", `<div data-kind="theorem" id="thm:a"><p>1</p></div><p><a href="thm:a">a</a> <l3-math>x</l3-math></p>`)
	if !strings.Contains(got, `<a href="#thm:a">`) || !strings.Contains(got, `<code class="tex">x</code>`) {
		t.Errorf("the text is %s", got)
	}
}

func TestMarks(t *testing.T) {
	got := Marks("a<l3-item>thm:x</l3-item>b<l3-item>eq:y</l3-item>", func(label string) string { return "(" + label + ")" })
	if got != "a(thm:x)b(eq:y)" {
		t.Error(got)
	}
}

func TestBlock(t *testing.T) {
	const text = `<p>a</p><div class="block" id="thm:a"><p>b</p><div class="line">c</div><div>d</div></div><figure class="block" id="fig:a"><figcaption>e</figcaption></figure><p id="thm:b">f</p><pre>g</pre>`
	for label, want := range map[string]string{
		"thm:a": `<div class="block" id="thm:a"><p>b</p><div class="line">c</div><div>d</div></div>`,
		"fig:a": `<figure class="block" id="fig:a"><figcaption>e</figcaption></figure>`,
		"thm:b": `<p id="thm:b">f</p>`,
		"thm:c": "",
		`a"b`:   "",
	} {
		if got := Block(text, label); got != want {
			t.Errorf("the block %s is %q, want %q", label, got, want)
		}
	}
	if got := Block(`<div id="x"><p>`, "x"); got != "" {
		t.Errorf("a block with no end is %q", got)
	}
}

func TestDefinition(t *testing.T) {
	const text = `<p>A <strong>line</strong> here.</p>
<div class="block" data-kind="definition" id="def:rank"><p><span class="head">Definition.</span> The <strong>rank</strong> of a <strong>big matrix</strong>.</p><div>x</div></div>
<hr>
<div class="block" data-kind="remark"><p>A <strong>pivot</strong>.</p></div>
<h2>More</h2>
<p>The <strong>row  <math><mi>x</mi><annotation encoding="application/x-tex">x</annotation></math></strong> is</p>
<span class="display"><span class="number">(1)</span></span>
<p class="cont">with this.</p>
<p>The end.</p>
<ul><li>a <strong>Free variable</strong></li></ul>`
	for _, c := range []struct{ name, part, label string }{
		{"line", `<p>A <strong>line</strong> here.</p>`, ""},
		{"big matrix", `<div class="block" data-kind="definition" id="def:rank"><p><span class="head">Definition.</span> The <strong>rank</strong> of a <strong>big matrix</strong>.</p><div>x</div></div>`, "def:rank"},
		{"pivot", `<div class="block" data-kind="remark"><p>A <strong>pivot</strong>.</p></div>`, ""},
		{"free variable", `<ul><li>a <strong>Free variable</strong></li></ul>`, ""},
		{"matrix", "", ""},
	} {
		if part, label := Definition(text, "none", c.name); part != c.part || label != c.label {
			t.Errorf("the definition of %s is %q with the label %q", c.name, part, label)
		}
	}
	part, _ := Definition(text, "row x")
	if !strings.HasPrefix(part, "<p>The <strong>row") || !strings.HasSuffix(part, `<p class="cont">with this.</p>`) {
		t.Errorf("a definition with a formula is %q", part)
	}
	if part, _ := Definition("<strong>a", "a"); part != "" {
		t.Errorf("a text with no end gives %q", part)
	}
}

func TestStart(t *testing.T) {
	const all = 100
	for _, c := range []struct {
		part  string
		most  int
		start string
	}{
		{"", all, ""},
		{`<div class="block" data-kind="theorem" id="thm:a"><p><span class="head">Theorem 1.</span><l3-item>thm:a</l3-item> Two <a href="#x">big <em>lines</em></a>,
and &lt; <strong id="b">one</strong>.</p></div>`, all, `Two big <em>lines</em>, and &lt; <strong>one</strong>.`},
		{`<p>For <math display="inline"><mi>n</mi></math>-th</p>
<span class="display" id="eq:a"><math display="block"><mi>x</mi></math><span class="number">(1)</span><l3-item>eq:a</l3-item></span><p class="cont">with</p>`, all, `For <math display="inline"><mi>n</mi></math>-th <math><mi>x</mi></math> with`},
		{`<ol><li><p>one</p></li><li><p>two</p></li></ol>`, all, "one two"},
		{`<p>See</p><figure class="block"><img src="a"><figcaption>b</figcaption></figure><p>c</p>`, all, "See"},
		{`<figure class="block"><img src="a"></figure>`, all, ""},
		{`<p>end <span class="qed">∎</span></p>`, all, "end"},
		{`<p>aaaa bbbb <em>cccc dddd eeee</em> ffff</p>`, 17, "aaaa bbbb <em>cccc…</em>"},
		{`<p>aaaa bbbb cccc <math><mi>x</mi><mi>y</mi><mi>z</mi></math> dd</p>`, 17, "aaaa bbbb cccc …"},
	} {
		if got := Start(c.part, c.most); got != c.start {
			t.Errorf("the start of %s is\n%s and not\n%s", c.part, got, c.start)
		}
	}
}

func TestPrompts(t *testing.T) {
	mark := func(n int, prompt string) string { return fmt.Sprintf("[%d:%d]", n, len(prompt)) }
	const head = `<div class="block" data-kind="exercise"><p>x</p></div><h2>Talk about it</h2>`
	for _, c := range []struct{ in, want string }{
		{"\n<ol>\n<li><p>a</p><ul><li>b</li></ul></li>\n<li>c</li>\n</ol>\n", "\n<ol>\n<li><p>a</p><ul><li>b</li></ul>[1:27]</li>\n<li>c[2:1]</li>\n</ol>\n"},
		{`<p>Choose one.</p><ul><li>a</li></ul><p>Or this.</p>`, `<p>Choose one.</p><ul><li>a[1:1]</li></ul><p>Or this.</p>[2:15]`},
		{`<p>a</p><p>b <strong>c</strong></p>`, `<p>a</p>[1:8]<p>b <strong>c</strong></p>[2:27]`},
		{`<div class="block" data-kind="exercise"><p>x</p></div>`, `<div class="block" data-kind="exercise"><p>x</p></div>`},
		{``, ``},
		{`<p>no end`, `<p>no end`},
	} {
		if got := Prompts(head+c.in, mark); got != head+c.want {
			t.Errorf("%s\ngives %s\n  not %s", c.in, got, head+c.want)
		}
	}
	page := head + "<ol><li><p>Is\n <l3>a &lt; b</l3>?</p></li><li>" + strings.Repeat("long ", 30) + "</li></ol>"
	if html, words := PromptAt(page, 1); html != "<p>Is\n <l3>a &lt; b</l3>?</p>" || words != "Is a < b?" {
		t.Errorf("the prompt is %q with the words %q", html, words)
	}
	if _, words := PromptAt(page, 2); words != strings.Repeat("long ", 23)+"long…" {
		t.Errorf("the long prompt has the words %q", words)
	}
	if html, words := PromptAt(page, 3); html != "" || words != "" {
		t.Errorf("there is no third prompt, and it is %q with the words %q", html, words)
	}
	if got := Prompts("<p>no heading</p>", mark); got != "<p>no heading</p>" {
		t.Error(got)
	}
}

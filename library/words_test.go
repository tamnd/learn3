package library

import "testing"

func TestWords(t *testing.T) {
	const x = `<math><semantics><mi>x</mi><annotation encoding="application/x-tex"> x
 &lt; 1</annotation></semantics></math>`
	for in, want := range map[string]string{
		"<p>Two  big\n lines.</p>\n<p>And&nbsp;more.</p>\n":                                       "Two big lines. And more.",
		"<p>For " + x + " it costs $5 and \\.</p>":                                                `For $x < 1$ it costs \$5 and \\.`,
		`<p><span class="head">Theorem 1.</span><l3-item>thm:a</l3-item> Yes.</p>`:                "Theorem 1. Yes.",
		`<p>A<span class="more"><a href="/x">Ask</a></span> b<details class="answer">c</details>`: "A b",
		`<math><mi>x</mi><annotation>\text{if $n$ costs \$1}</annotation></math>`:                 `$\text{if \(n\) costs \$1}$`,
		`<math><mi>y</mi></math>`:                                                                 "$y$",
		"":                                                                                        "",
	} {
		if got := Words(in); got != want {
			t.Errorf("the words of %q are %q, want %q", in, got, want)
		}
	}
}

func TestSum(t *testing.T) {
	one := Sum(`<p><span class="head">Theorem 1.2 (Rank).</span> See <a href="/ref/math/thm:a">Theorem 1.1</a>.</p><span class="number">(3)</span>`)
	for _, same := range []string{
		`<p><span class="head">Theorem 2.5 (Rank).</span> See <a href="/ref/math/thm:a">Theorem 4</a>.</p><span class="number">(7)</span>`,
		`<div><p><span class="head">Theorem 1.2 (Rank).</span><l3-item>thm:x</l3-item> See  <a href="/ref/math/thm:a">it</a>.</p></div>`,
	} {
		if Sum(same) != one {
			t.Errorf("the sum changes for %q", same)
		}
	}
	for _, other := range []string{
		`<p><span class="head">Theorem 1.2 (Ranks).</span> See <a href="/ref/math/thm:a">Theorem 1.1</a>.</p>`,
		`<p><span class="head">Theorem 1.2 (Rank).</span> See <a href="/ref/math/thm:b">Theorem 1.1</a>.</p>`,
		`<p><span class="head">Theorem 1.2 (Rank).</span> See <a href="/ref/math/thm:a">Theorem 1.1</a>. <img src="/a.svg"></p>`,
		"",
	} {
		if Sum(other) == one {
			t.Errorf("the sum is the same for %q", other)
		}
	}
	if Sum("a", "b") == Sum("ab") || Sum(`<a href="https://a">x</a>`) == Sum(`<a href="https://a">y</a>`) || Sum(`<a href="/ref/concept:math/rank">rank</a>`) == Sum(`<a href="/ref/concept:math/rank">ranks</a>`) {
		t.Error("two texts have the same sum")
	}
}

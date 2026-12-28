package doc_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/ref"
)

type fake struct{}

func (fake) MathML(tex string, display bool) (string, error) {
	if i := strings.Index(tex, `\bad`); i >= 0 {
		line := strings.Count(tex[:i], "\n") + 1
		return "", &doc.MathError{Line: line, Column: i - strings.LastIndexByte(tex[:i], '\n'), Message: "unknown command"}
	}
	if display {
		return "<M>" + strings.TrimSpace(tex) + "</M>", nil
	}
	return "<m>" + tex + "</m>", nil
}

var cards = map[ref.Ref]ref.Card{
	{Kind: ref.Concept, Key: "math/rank"}:               {Title: "Rank of a matrix", URL: "/math/concept/rank", Subtitle: "The size of the image"},
	{Kind: ref.Statement, Key: "math/thm:rank-nullity"}: {Title: "Theorem 3.1 & more", URL: "/math/A1#thm"},
	{Kind: ref.Exercise, Key: "math/exr:rank-of-sum"}:   {Title: "Exercise 4.7", URL: "/math/A1#exr"},
	{Kind: ref.User, Key: "@kim"}:                       {Title: "Kim", URL: "/@kim"},
	{Kind: ref.Tag, Key: "reading-log"}:                 {Title: "#reading-log", URL: "/tag/reading-log"},
	{Kind: ref.Statement, Key: "physics/law:ohm"}:       {Title: "Ohm", URL: "/physics/ohm"},
	{Kind: ref.Concept, Key: "math/không-gian-vectơ"}:   {Title: "Không gian vectơ", URL: "/v"},
}

func show(t *testing.T, src string, p doc.Profile) (string, []doc.Problem) {
	t.Helper()
	d, problems := doc.Parse(src, p.In("math"))
	stored, more := (&doc.Renderer{Math: fake{}}).Render(d)
	return strings.TrimSpace(doc.Fill(stored, doc.View{Cards: cards})), append(problems, more...)
}

func TestHTML(t *testing.T) {
	const rel = ` rel="nofollow ugc noopener"`
	for _, c := range []struct {
		name, src, want string
		p               doc.Profile
		problems        int
	}{
		{"markdown", "a *b* **c** `d<e` ~~f~~", "<p>a <em>b</em> <strong>c</strong> <code>d&lt;e</code> <del>f</del></p>", doc.Page, 0},
		{"new line in a page", "a\nb", "<p>a\nb</p>", doc.Page, 0},
		{"new line in a post", "a\nb", "<p>a<br>\nb</p>", doc.Post, 0},
		{"card", "::: card\nWhat?\n---\nThat.\n:::", "<div class=\"block card\"><p class=\"kind\">Card</p>\n<p>What?</p>\n<hr>\n<p>That.</p>\n</div>", doc.Note, 0},
		{"heading levels", "### One\n\n## Two\n\n#### Three\n\n### Four", "<h2 id=\"h-one\">One</h2>\n<h2 id=\"h-two\">Two</h2>\n<h3 id=\"h-three\">Three</h3>\n<h3 id=\"h-four\">Four</h3>", doc.Page, 0},
		{"heading", "# One\n\n## One", "<h2 id=\"h-one\">One</h2>\n<h3 id=\"h-one.2\">One</h3>", doc.Page, 0},
		{"heading in a post is text", "# One", "<p># One</p>", doc.Post, 0},
		{"lists", "3. a\n4. b", "<ol start=\"3\">\n<li>a</li>\n<li>b</li>\n</ol>", doc.Post, 0},
		{"table", "| a | b |\n| - | -: |\n| $x$ | 2 |", "<div class=\"table\"><table>\n<thead><tr><th>a</th><th class=\"right\">b</th></tr></thead><tbody>\n<tr><td><m>x</m></td><td class=\"right\">2</td></tr>\n</tbody></table></div>", doc.Page, 0},
		{"line", "# a [b](https://c.d) @kim **e** `f`\n$$x$$ <i>", "# a [b](https://c.d) @kim <strong>e</strong> <code>f</code>\n<m>x</m> &lt;i&gt;", doc.Line, 0},
		{"escapes", `\*a\* \$5 &amp; &lt;b&gt; AT&T`, "<p>*a* $5 &amp; &lt;b&gt; AT&amp;T</p>", doc.Post, 0},

		{"formula", "Let $a_1*b*c$ be", "<p>Let <m>a_1*b*c</m> be</p>", doc.Post, 0},
		{"money", "It costs $5 or $10.", "<p>It costs $5 or $10.</p>", doc.Post, 0},
		{"a dollar with a space", "a $ b $ c", "<p>a $ b $ c</p>", doc.Post, 0},
		{"dollar in a formula", `$a\$b$`, `<p><m>a\$b</m></p>`, doc.Post, 0},
		{"formula in code", "`$x$`", "<p><code>$x$</code></p>", doc.Post, 0},
		{"formula over two lines", "$a +\nb$", "<p><m>a +\nb</m></p>", doc.Post, 0},
		{"display in a line", "so $$x$$.", "<p>so <M>x</M>.</p>", doc.Post, 0},
		{"display on its lines", "$$\n- x\n= y\n$$", "<div class=\"display\"><M>- x\n= y</M></div>", doc.Post, 0},
		{"display after text", "so\n$$x$$\nand", "<p>so</p>\n<div class=\"display\"><M>x</M></div>\n<p>and</p>", doc.Post, 0},
		{"display with a full stop", "$$\nx\n$$.", "<div class=\"display\"><M>x</M>.</div>", doc.Post, 0},
		{"display in a quote", "> $$\n> x\n> $$", "<blockquote>\n<div class=\"display\"><M>x</M></div>\n</blockquote>", doc.Post, 0},
		{"display with no end", "$$\nx", "<p>$$<br>\nx</p>", doc.Post, 1},
		{"wrong formula", `a $x \bad$ b`, `<p>a <code class="tex" title="unknown command">x \bad</code> b</p>`, doc.Post, 1},

		{"concept", "[[rank]] and [[Rank|the *rank*]]", `<p><a class="ref concept" href="/math/concept/rank" title="The size of the image">rank</a> and <a class="ref concept" href="/math/concept/rank" title="The size of the image">the *rank*</a></p>`, doc.Post, 0},
		{"concept with accents", "[[Không gian vectơ]]", `<p><a class="ref concept" href="/v">Không gian vectơ</a></p>`, doc.Post, 0},
		{"a concept that is not there", "[[nothing<]]", `<p><span class="ref none">nothing&lt;</span></p>`, doc.Post, 0},
		{"label", "By @thm:rank-nullity.", `<p>By <a class="ref stmt" href="/math/A1#thm">Theorem 3.1 &amp; more</a>.</p>`, doc.Post, 0},
		{"label with a subject", "@physics/law:ohm", `<p><a class="ref stmt" href="/physics/ohm">Ohm</a></p>`, doc.Post, 0},
		{"label that is not there", "@thm:no", `<p><span class="ref none">@thm:no</span></p>`, doc.Post, 0},
		{"person", "Hi @Kim: look (@kim)", `<p>Hi <a class="ref user" href="/@kim">Kim</a>: look (<a class="ref user" href="/@kim">Kim</a>)</p>`, doc.Post, 0},
		{"mail is not a person", "a@kim.org x@kim", `<p><a href="mailto:a@kim.org"` + rel + `>a@kim.org</a> x@kim</p>`, doc.Post, 0},
		{"tag", "#Reading-Log #1 a#b # c", `<p><a class="ref tag" href="/tag/reading-log">#Reading-Log</a> #1 a#b # c</p>`, doc.Post, 0},

		{"link", "[a](https://b.org/?x=1&y=2)", `<p><a href="https://b.org/?x=1&amp;y=2"` + rel + `>a</a></p>`, doc.Post, 0},
		{"bare link", "see https://b.org/@kim#x.", `<p>see <a href="https://b.org/@kim#x"` + rel + `>https://b.org/@kim#x</a>.</p>`, doc.Post, 0},
		{"reference in a link", "[a @kim](https://b.org)", `<p><a href="https://b.org"` + rel + `>a @kim</a></p>`, doc.Post, 0},
		{"script link", "[a](javascript:alert(1))", "<p>a</p>", doc.Post, 1},
		{"script link with entities", "[a](java&#115;cript:alert(1)) [b](&#x6A;avascript:x)", "<p>a b</p>", doc.Post, 2},
		{"data link", "<data:text/html,x>", "<p>data:text/html,x</p>", doc.Post, 1},
		{"link without a scheme", "[a](//b.org)", "<p>a</p>", doc.Post, 1},
		{"picture", "![a \"b\"](blob:abc1)", `<p><img src="/blob/abc1" alt="a &#34;b&#34;" loading="lazy"></p>`, doc.Post, 0},
		{"picture from another site", "![a](https://b.org/x.png)", `<p><a href="https://b.org/x.png"` + rel + `>a</a></p>`, doc.Post, 1},

		{"html", "<b onclick=x>a</b> <!-- c -->", "<p>&lt;b onclick=x&gt;a&lt;/b&gt; &lt;!-- c --&gt;</p>", doc.Page, 0},
		{"html block", "<script>\nalert(1)\n</script>", "<p>&lt;script&gt;\nalert(1)\n&lt;/script&gt;</p>", doc.Page, 0},
		{"our own marks", `<x-ref k="tag:a" w="a">b</x-ref> <x-word k="proof">`, "<p>&lt;x-ref k=&#34;tag:a&#34; w=&#34;a&#34;&gt;b&lt;/x-ref&gt; &lt;x-word k=&#34;proof&#34;&gt;</p>", doc.Page, 0},

		{"theorem", "::: theorem Rank and nullity\nLet $x$.\n:::\nAfter", "<div class=\"block theorem\"><p class=\"kind\">Theorem <span class=\"title\">Rank and nullity</span></p>\n<p>Let <m>x</m>.</p>\n</div>\n<p>After</p>", doc.Page, 0},
		{"block in a block", "::: theorem\na\n::: proof\n- b\n:::\n:::\nc", "<div class=\"block theorem\"><p class=\"kind\">Theorem</p>\n<p>a</p>\n<div class=\"block proof\"><p class=\"kind\">Proof</p>\n<ul>\n<li>b</li>\n</ul>\n</div>\n</div>\n<p>c</p>", doc.Page, 0},
		{"end in code is no end", "::: proof\n```\n:::\n```\n:::", "<div class=\"block proof\"><p class=\"kind\">Proof</p>\n<pre><code>:::\n</code></pre>\n</div>", doc.Page, 0},
		{"theorem in a message", "::: theorem\na\n:::", "<p>a</p>", doc.Message, 1},
		{"block with no end", "::: proof\na", "<div class=\"block proof\"><p class=\"kind\">Proof</p>\n<p>a</p>\n</div>", doc.Page, 1},
		{"spoiler", "::: spoiler exr:rank-of-sum\nUse $x$.\n:::", "<details class=\"spoiler\"><summary>Solution: Exercise 4.7</summary><div>\n<p>Use <m>x</m>.</p>\n</div></details>", doc.Message, 0},
		{"spoiler with no label", "::: spoiler\na\n:::", "<details class=\"spoiler\"><summary>Hidden</summary><div>\n<p>a</p>\n</div></details>", doc.Message, 0},

		{"lean", "```lean\ntheorem a : 1 = 1 := by rfl -- <ok>\n```", `<pre><code class="language-lean"><span class="k">theorem</span> a : <span class="n">1</span> = <span class="n">1</span> := <span class="k">by</span> rfl <span class="c">-- &lt;ok&gt;</span>` + "\n</code></pre>", doc.Post, 0},
		{"code with a strange language", "```\"><script>\nx\n```", "<pre><code class=\"language-script\">x\n</code></pre>", doc.Post, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, problems := show(t, c.src, c.p)
			if got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			if len(problems) != c.problems {
				t.Errorf("problems %v, want %d", problems, c.problems)
			}
		})
	}
}

func TestProblemsHaveAPlace(t *testing.T) {
	for _, c := range []struct {
		src          string
		line, column int
	}{
		{"é $x \\bad$", 1, 6},
		{"a\n\n$$\nx\n  \\bad\n$$", 5, 3},
		{"a\n\n> $$ x", 3, 3},
		{"a\n::: proof\nb", 2, 1},
		{"a\n[b](ftp://c)", 2, 2},
	} {
		_, problems := show(t, c.src, doc.Page)
		if len(problems) != 1 || problems[0].Line != c.line || problems[0].Column != c.column {
			t.Errorf("%q gave %v, want line %d and column %d", c.src, problems, c.line, c.column)
		}
	}
}

func TestRead(t *testing.T) {
	src := "# On [[rank]]\n\nFor #algebra and #Algebra, @kim used @thm:rank-nullity \\& $x$ in @exr:rank-of-sum. `@none` ![p](blob:p1)\n\n::: spoiler exr:other\nsecret @lem:in\n:::\n\n::: card\nQ [[rank]]\n\n---\n\nA\n:::\n"
	d, problems := doc.Parse(src, doc.Note.In("math"))
	if len(problems) > 0 {
		t.Error(problems)
	}
	var got []string
	for _, r := range d.Refs() {
		got = append(got, r.String())
	}
	want := []string{"concept:math/rank", "user:@kim", "stmt:math/thm:rank-nullity", "exercise:math/exr:rank-of-sum", "exercise:math/exr:other", "stmt:math/lem:in"}
	if !slices.Equal(got, want) {
		t.Errorf("Refs gave %v", got)
	}
	if got := d.Tags(); !slices.Equal(got, []string{"algebra"}) {
		t.Errorf("Tags gave %v", got)
	}
	if got := d.Pictures(); !slices.Equal(got, []string{"p1"}) {
		t.Errorf("Pictures gave %v", got)
	}
	if got, want := d.Text(), "On rank\nFor #algebra and #Algebra, @kim used @thm:rank-nullity & x in @exr:rank-of-sum. @none p\n(hidden)\nQ rank\nA"; got != want {
		t.Errorf("Text gave %q, want %q", got, want)
	}
	cards := slices.Collect(d.Blocks("card"))
	if len(cards) != 1 || cards[0].Source != "Q [[rank]]\n\n---\n\nA\n" || cards[0].Line != 9 {
		t.Errorf("Blocks gave %+v", cards)
	}
	if h := d.Headings(); len(h) != 1 || h[0] != (doc.Heading{Level: 1, Text: "On rank", ID: "h-on-rank"}) {
		t.Errorf("Headings gave %v", h)
	}
	stored, _ := (&doc.Renderer{}).Render(d)
	if got := len(doc.Marks(stored)); got != 7 {
		t.Errorf("Marks gave %d references, want 7: %v", got, doc.Marks(stored))
	}
}

func TestLinks(t *testing.T) {
	d, _ := doc.Parse("[a](https://a.example/x) https://b.example www.c.example <kim@d.example> [e][1] [a](https://a.example/x)\n\n[f](javascript:alert) [g](#top) `https://h.example`\n\n::: spoiler\n[i](http://i.example)\n:::\n\n[1]: https://e.example\n[2]: https://j.example\n", doc.Post)
	want := []string{"https://a.example/x", "https://b.example", "http://www.c.example", "mailto:kim@d.example", "https://e.example", "http://i.example"}
	if got := d.Links(); !slices.Equal(got, want) {
		t.Errorf("Links gave %q, want %q", got, want)
	}
}

func TestMaySpoil(t *testing.T) {
	long := strings.Repeat("x + ", 30) + "x"
	for _, c := range []struct {
		src  string
		want int
	}{
		{"See @exr:a.", 0},
		{"See @exr:a.\n\n$$" + long + "$$", 1},
		{"See @exr:a.\n\n::: proof\nb\n:::", 1},
		{"See @exr:a.\n\n::: spoiler exr:a\n$$" + long + "$$\n:::", 0},
		{"A proof.\n\n$$" + long + "$$", 0},
	} {
		d, _ := doc.Parse(c.src, doc.Page.In("math"))
		if got := d.MaySpoil(); len(got) != c.want {
			t.Errorf("%q gave %v, want %d", c.src, got, c.want)
		}
	}
}

// A page can show more about a reference, but not about one that the reader has not opened.
func TestShown(t *testing.T) {
	d, _ := doc.Parse("See @thm:a.\n\n::: spoiler exr:b\nUse @thm:c.\n:::\n\nThen @lem:d and @thm:a.\n\n::: spoiler\n@lem:e\n:::\n", doc.Post.In("math"))
	html, _ := (&doc.Renderer{}).Render(d)
	if got := fmt.Sprint(doc.Shown(html)); got != "[stmt:math/thm:a exercise:math/exr:b stmt:math/lem:d]" {
		t.Errorf("a reader sees %s", got)
	}
	if got := doc.Marks(html); len(got) != 5 {
		t.Errorf("the text has %v", got)
	}
}

func TestOpenSpoiler(t *testing.T) {
	d, _ := doc.Parse("::: spoiler exr:a\nb\n:::", doc.Post.In("math"))
	stored, _ := (&doc.Renderer{}).Render(d)
	got := doc.Fill(stored, doc.View{Open: func(r ref.Ref) bool { return r.Key == "math/exr:a" }, Word: func(k string) string { return "<" + k + ">" }})
	if want := `<details class="spoiler" open><summary>&lt;solution&gt;</summary>`; !strings.HasPrefix(got, want) {
		t.Errorf("got %s", got)
	}
}

func TestLimits(t *testing.T) {
	r := &doc.Renderer{Math: fake{}}
	d, _ := doc.Parse(strings.Repeat("$x$ ", 60), doc.Message)
	out, problems := r.Render(d)
	if n := strings.Count(out, "<m>"); n != 50 || len(problems) != 1 {
		t.Errorf("%d formulas and the problems %v", n, problems)
	}
	d, _ = doc.Parse("$"+strings.Repeat("x", doc.MaxFormula+1)+"$", doc.Page)
	if out, problems = r.Render(d); strings.Contains(out, "<m>") || len(problems) != 1 {
		t.Errorf("a long formula gave %v", problems)
	}
	d, problems = doc.Parse("@thm:a", doc.Page)
	if len(problems) != 1 || len(d.Refs()) != 0 {
		t.Errorf("a label with no subject gave %v and %v", problems, d.Refs())
	}
}

// Texts that are made to be slow must not be slow.
func TestHostileTexts(t *testing.T) {
	const n = 20_000
	for name, src := range map[string]string{
		"dollars":     strings.Repeat("$a ", n),
		"two dollars": strings.Repeat("$$a\n\n", n/2),
		"odd dollars": "$$ " + strings.Repeat("$ ", n),
		"brackets":    strings.Repeat("[[a", n),
		"quotes":      strings.Repeat(">", n),
		"blocks":      strings.Repeat("::: proof\n", n),
		"ends":        strings.Repeat("::: proof\n", 6) + strings.Repeat("a\n:::\n", n),
		"emphasis":    strings.Repeat("*a_", n),
		"ats":         strings.Repeat("@a", n),
		"hashes":      strings.Repeat("#a", n),
		"comments":    "```lean\n" + strings.Repeat("/-", n) + "\n```",
		"bad links":   strings.Repeat("[a](x:y) ", n/5),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			d, _ := doc.Parse(src, doc.Page.In("math"))
			out, _ := (&doc.Renderer{Math: fake{}}).Render(d)
			doc.Fill(out, doc.View{})
			d.Text()
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("took %v", took)
			} else {
				t.Log(took)
			}
		})
	}
}

func FuzzDoc(f *testing.F) {
	for _, s := range []string{"$x$ [[a|b]] @thm:c #d", "::: spoiler exr:a\n> $$\n> x\n:::", "| a |\n| - |\n| $x$ |", "1. a\n   ::: proof\n   b\n", "[a](javascript:b) <c>", "\t:::\n\t$$x", "```lean\n\"\\"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, p := range []doc.Profile{doc.Message, doc.Note.In("math")} {
			d, _ := doc.Parse(src, p)
			stored, _ := (&doc.Renderer{Math: fail{}}).Render(d)
			out := doc.Fill(stored, doc.View{Cards: cards})
			if err := onlyOurs(out); err != nil {
				t.Errorf("%q gave %v in\n%s", src, err, out)
			}
			d.Text()
			d.MaySpoil()
			for _, k := range p.Blocks {
				for range d.Blocks(k) {
				}
			}
		}
	})
}

type fail struct{}

func (fail) MathML(string, bool) (string, error) { return "", errors.New(`<"&`) }

func TestFinishAsksOnce(t *testing.T) {
	store := func(src string) string {
		d, _ := doc.Parse(src, doc.Post.In("math"))
		stored, _ := (&doc.Renderer{Math: fake{}}).Render(d)
		return stored
	}
	a, b, plain := store("I agree with @kim."), store("See [[rank]]."), store("No reference.")
	asked := 0
	look := func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
		asked++
		if len(refs) != 2 {
			t.Errorf("the references are %v", refs)
		}
		return cards, nil
	}
	if err := doc.Finish(t.Context(), look, doc.View{}, &a, &b, &plain); err != nil {
		t.Fatal(err)
	}
	if asked != 1 || !strings.Contains(a, `href="/@kim"`) || !strings.Contains(b, `href="/math/concept/rank"`) {
		t.Fatal(asked, a, b)
	}
	failed := errors.New("the database is away")
	c := store("Hello @kim.")
	if err := doc.Finish(t.Context(), func(context.Context, []ref.Ref) (map[ref.Ref]ref.Card, error) { return nil, failed }, doc.View{}, &c); !errors.Is(err, failed) {
		t.Fatal(err)
	}
}

func TestCopy(t *testing.T) {
	src := "The [[rank]] of [[my note|this map]] and `[[my note]]`.\n\n::: card\nWhat is [[my note]]?\n---\nA map.\n:::\n\n- One\n  ::: card\n  Two\n  :::\n- [[My note]] ế [[my note]]\n\n| a | b |\n|---|---|\n| [[my note]] | c |\n\n::: proof\n[[my note]]\n:::\n\n::: card\nNo end"
	want := "The [[rank]] of this map and `[[my note]]`.\n\n\n- One\n  - My note ế my note\n\n| a | b |\n|---|---|\n| my note | c |\n\n::: proof\nmy note\n:::\n\n::: card\nNo end"
	d, _ := doc.Parse(src, doc.Note.In("math"))
	if got := d.Copy("card", func(r ref.Ref) bool { return r.Key == "math/my-note" }); got != want {
		t.Errorf("the copy is %q", got)
	}
}

func TestSides(t *testing.T) {
	for in, want := range map[string][2]string{
		"What?\n---\nThat.\n":                     {"What?", "That."},
		"What?\n\n  -----  \n\nThat.\n---\nMore.": {"What?", "That.\n---\nMore."},
		"No answer":                                   {"No answer", ""},
		"---\nNo question":                            {"", "No question"},
		"```\n---\n```\nWhat?\n---\nThat.":            {"```\n---\n```\nWhat?", "That."},
		"$$\n---\nx\n$$\n---\nThat.":                  {"$$\n---\nx\n$$", "That."},
		"$$x$$\n---\nThat.":                           {"$$x$$", "That."},
		"- a\n- b\n---\n--\nThat.":                    {"- a\n- b", "--\nThat."},
		"| a | b |\n| --- | --- |\n| 1 | 2 |\n---\n2": {"| a | b |\n| --- | --- |\n| 1 | 2 |", "2"},
	} {
		front, back := doc.Block{Source: in}.Sides()
		if front != want[0] || back != want[1] {
			t.Errorf("%q gives %q and %q", in, front, back)
		}
	}
}

// A person who finished an exercise sees the solutions of it without a click. One question is enough for all texts.
func TestOpened(t *testing.T) {
	var texts [2]string
	for i, s := range []string{"::: spoiler exr:a\nb\n:::\n\n::: spoiler exr:c\nd\n:::", "::: spoiler exr:a\ne\n:::"} {
		d, _ := doc.Parse(s, doc.Post.In("math"))
		texts[i], _ = (&doc.Renderer{}).Render(d)
	}
	plain, asked := "<p>a</p>", 0
	v := doc.View{Word: func(k string) string { return k }, Opened: func(_ context.Context, list []ref.Ref) (map[ref.Ref]bool, error) {
		asked++
		if len(list) < 2 {
			t.Errorf("the question has %v", list)
		}
		return map[ref.Ref]bool{{Kind: ref.Exercise, Key: "math/exr:a"}: true}, nil
	}}
	if err := doc.Finish(t.Context(), nil, v, &texts[0], &texts[1], &plain); err != nil {
		t.Fatal(err)
	}
	if a, b := strings.Count(texts[0], " open>"), strings.Count(texts[1], " open>"); a != 1 || b != 1 || asked != 1 {
		t.Errorf("%d and %d texts are open after %d questions", a, b, asked)
	}
	if err := doc.Finish(t.Context(), nil, v, &plain); err != nil || asked != 1 {
		t.Errorf("a page without a hidden text asked, or gave %v", err)
	}
}

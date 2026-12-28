package search

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
)

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"The kernels of Matrices":          "the kernel of matrix",
		"Zorn's lemma, Zorn’s":             "zorn lemma zorn",
		"hoà HÒA hạng của ma trận":         "hoa/hòa hoa/hòa hang/hạng cua/của ma tran/trận",
		"đường thẳng":                      "duong/đường thang/thẳng",
		"Hölder, Poincaré":                 "holder/hölder poincare/poincaré",
		"bases, classes, processes, focus": "basis class process focus",
		"normal normalizer":                "normal normalizer",
		"vector spaces over 2-groups":      "vector space over 2 group",
		"線形 map":                           "線 形 map",
		`costs \$5`:                        "cost 5",
		`let $T\colon V\to W$ be`:          "let §°t §colon §°v §to §°w be",
		"":                                 "",
		"$":                                "",
	} {
		var got []string
		for w := range all(in) {
			if w.exact != "" {
				w.plain += "/" + w.exact
			}
			got = append(got, w.plain)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q: %q, want %q", in, s, want)
		}
	}
}

// A text and the pieces of it are the same.
func TestCut(t *testing.T) {
	for _, s := range []string{"", " ", "a b", "x線形y", "Zorn's", strings.Repeat("a", 200), "é\u0301 \u0301", "\xff\xfe a"} {
		var b strings.Builder
		for _, p := range cut(s) {
			b.WriteString(p.text)
		}
		if b.String() != s {
			t.Errorf("%q: %q", s, b.String())
		}
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{
		`\ker(T)`:                               "ker °t",
		`\R^n`:                                  "°r n",
		`\mathbb{R}^{n}`:                        "°r n",
		`\operatorname{rank} A = 12`:            "rank °a 12",
		`\operatorname{Hom}(V,W)`:               "°hom °v °w",
		`\text{for all }x`:                      "for all x",
		`\text{if $x>0$}`:                       "if x 0",
		`\begin{pmatrix}a&b\\c&d\end{pmatrix}`:  "a b c d",
		`\left(\frac{a}{b}\right)\,\mathrm{d}x`: "a b d x",
		`\Gamma\gamma`:                          "°gamma gamma",
		`α+β`:                                   "α β",
		`\`:                                     "",
		`{`:                                     "",
		`\text{`:                                "",
		`\operatorname`:                         "",
		`\operatorname{ker`:                     "ker",
		`x^{2}_{1`:                              "x 2 1",
	} {
		if got := strings.Join(names(in), " "); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestLine(t *testing.T) {
	got := line(access.Text{Title: "Hạng của $T$", Body: "The rank."}, "§§p")
	if want := "hang cua §°t § the rank § ¶hang hạng ¶hạng ¶cua của ¶của ¶§°t §§p"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := line(access.Text{}); got != "§ §" {
		t.Errorf("%q", got)
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"rank":                  "rank|§rank|§°rank",
		"the rank":              "rank|§rank|§°rank",
		"what is the":           "what|§what|§°what, is|§is|§°is, the|§the|§°the",
		"hạng của":              "hang|§hang|§°hang=hạng",
		"của":                   "cua|§cua|§°cua=của",
		"T":                     "t|§°t",
		"x":                     "x|§x",
		`"vector spaces"`:       "vector space",
		`"vector`:               "vector",
		`“vector spaces” basis`: "vector space, basis|§basis|§°basis",
		`$\ker T$`:              "§ker, §°t",
		`\ker T`:                "§ker, §°t",
		`dimension of \ker T`:   "dimension|§dimension|§°dimension, §ker, §°t",
		`x^2 + y^2`:             "§x, §2, §y",
		"rank rank":             "rank|§rank|§°rank",
		"":                      "",
		"?!":                    "",
	} {
		var got []string
		for _, x := range parse(in) {
			var forms []string
			for _, f := range x.any {
				forms = append(forms, strings.Join(f, " "))
			}
			s := strings.Join(forms, "|")
			if len(x.exact) > 0 {
				s += "=" + strings.Join(x.exact, " ")
			}
			got = append(got, s)
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%q: %q, want %q", in, s, want)
		}
	}
	if n := len(parse(strings.Repeat("a1 b2 c3 d4 e5 f6 g7 h8 i9 j10 k11 l12 m13 n14 ", 100))); n != maxTerms {
		t.Errorf("%d terms", n)
	}
}

func TestConditions(t *testing.T) {
	c := conditions(parse(`x "a b"`), Some)
	if len(c) != 2 {
		t.Fatalf("%d conditions", len(c))
	}
	if got, want := c[1].sqlite(), `(("x") OR ("§x")) OR (("a" + "b"))`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got, want := c[1].postgres(), `(('x') | ('§x')) | (('a' <-> 'b'))`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if n := len(conditions(parse("hạng"), All)); n != 4 {
		t.Errorf("%d conditions for a word with accents", n)
	}
}

func TestPart(t *testing.T) {
	long := strings.Repeat("word ", 100)
	for _, x := range []struct{ text, query, want string }{
		{"The rank of a map.", "rank", "The <mark>rank</mark> of a map."},
		{"Two vector spaces.", "vector space", "Two <mark>vector spaces</mark>."},
		{"Look at hàng and hạng.", "hạng", "Look at hàng and <mark>hạng</mark>."},
		{"Look at hàng.", "hạng", "Look at <mark>hàng</mark>."},
		{`The set $\ker T$ is <b>.`, "ker", `The set <mark><code class="tex">\ker T</code></mark> is &lt;b&gt;.`},
		{"No word.", "rank", "No word."},
		{"", "rank", ""},
		{"Số cột của nó là hạng của ma trận.", "hang cua ma tran", "Số cột của nó là <mark>hạng của ma trận</mark>."},
		{"a b c", `"b c"`, "a <mark>b c</mark>"},
		{"a c b", `"b c"`, "a c b"},
	} {
		if got := part(x.text, parse(x.query), nil); got != x.want {
			t.Errorf("%q in %q: %q, want %q", x.query, x.text, got, x.want)
		}
	}
	got := part(long+"end. The rank is here. "+long, parse("rank"), nil)
	if !strings.HasPrefix(got, "… The <mark>rank</mark> is here. word") || !strings.HasSuffix(got, "word …") {
		t.Errorf("%q", got)
	}
	if n := len(strings.Fields(got)); n != partWords+2 {
		t.Errorf("%d words", n)
	}
	// The place with both words is better than the first place with one of them.
	if got := part("The rank. "+long+"the rank and the kernel. "+long, parse("rank kernel"), nil); !strings.Contains(got, "<mark>kernel</mark>") {
		t.Errorf("%q", got)
	}
}

func TestRank(t *testing.T) {
	order := func(query string, texts ...access.Text) string {
		lines := make([]string, len(texts))
		for i, x := range texts {
			lines[i] = line(x)
		}
		points := rank(lines, parse(query))
		list := []byte("abcdefgh"[:len(texts)])
		slices.SortStableFunc(list, func(a, b byte) int {
			if points[a-'a'] > points[b-'a'] {
				return -1
			}
			return 1
		})
		return string(list)
	}
	for _, x := range []struct {
		name, query, want string
		texts             []access.Text
	}{
		{"title", "rank", "ba", []access.Text{{Title: "Kernel", Body: "rank rank rank"}, {Title: "Rank", Body: "It is a number."}}},
		{"whole title", "rank", "ba", []access.Text{{Title: "Rank and kernel", Body: "rank"}, {Title: "Rank", Body: "rank"}}},
		{"together", "vector space", "ba", []access.Text{{Body: "A space has a vector in it."}, {Body: "It is a vector space with it."}}},
		{"accents", "hạng", "ba", []access.Text{{Body: "một hàng"}, {Body: "một hạng"}}},
		{"length", "rank", "ba", []access.Text{{Body: "rank " + strings.Repeat("word ", 200)}, {Body: "rank word"}}},
		{"rare word", "rank kernel", "cab", []access.Text{{Body: "kernel word"}, {Body: "rank word"}, {Body: "rank kernel"}, {Body: "rank rank"}, {Body: "rank a b"}, {Body: "rank a c"}}[:3]},
	} {
		if got := order(x.query, x.texts...); got != x.want {
			t.Errorf("%s: %s, want %s", x.name, got, x.want)
		}
	}
	if got := rank(nil, parse("rank")); len(got) != 0 {
		t.Error("points for no lines")
	}
}

// Each question of the list has a best answer. The list keeps a change of the order from making other questions worse.
func TestQuestions(t *testing.T) {
	read := func(name string) (out [][]string) {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for l := range strings.Lines(string(b)) {
			out = append(out, strings.Split(strings.TrimSpace(l), " | "))
		}
		return out
	}
	type entry struct{ key, lang, line string }
	var all []entry
	for _, x := range read("texts.txt") {
		all = append(all, entry{x[0], "en", line(access.Text{Title: x[1], Body: x[2]})}, entry{x[0], "vi", line(access.Text{Title: x[3], Body: x[4]})})
	}
	questions := read("queries.txt")
	if len(questions) < 100 {
		t.Errorf("only %d questions", len(questions))
	}
	for _, q := range questions {
		terms := parse(q[1])
		var rows []row
		// These are the steps of a search: all words, all but one, some words.
		for _, need := range []int{len(terms), len(terms) - 1, 1} {
			for i, e := range all {
				n := 0
				for _, h := range measure(e.line, terms).hits {
					if h > 0 {
						n++
					}
				}
				if n >= max(need, 1) {
					rows = append(rows, row{Place: int64(i), Kind: "x", Name: e.key, Lang: e.lang, Words: e.line})
				}
			}
			if len(rows) > 0 {
				break
			}
		}
		var names []string
		for _, r := range order(rows, terms, q[0]) {
			names = append(names, r.Name)
		}
		if len(names) == 0 || !slices.Contains(strings.Split(q[2], " or "), names[0]) {
			t.Errorf("%s %q: %v, want %s first", q[0], q[1], names[:min(len(names), 4)], q[2])
		}
	}
}

func FuzzPart(f *testing.F) {
	f.Add(`The set $\ker T$ is "here"`, `"set" \ker`)
	f.Add("hạng của", "hạng $")
	f.Fuzz(func(t *testing.T, text, query string) {
		terms := parse(query)
		part(text, terms, nil)
		words := line(access.Text{Title: text, Body: text})
		rank([]string{words}, terms)
		vector(words)
		for _, c := range conditions(terms, Most) {
			c.sqlite()
			c.postgres()
		}
	})
}

package search

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxTerms is how many words of a question count, and maxQuery its length in letters.
const (
	maxTerms = 12
	maxQuery = 300
)

// term is one part of a question: a word, some words in quotes, or a name in a formula.
type term struct {
	any   [][]string // the forms that the index can have. Each one is a word, or some words one after the other
	exact []string   // the words with their accents. All of them are in the text
	stop  bool       // a word as "the", which counts only when there is no other word
	weak  bool       // a word without accents that is perhaps such a word, as "cua"
}

// Words that say nothing about the subject of a text. The Vietnamese ones need their accents, because "la" and "cua" can also be other words.
var (
	stops = set(`a an the of in on at to for and or is are be by with from as that this these it its which what when how why who does do did can i we you if than there`)
	muted = set(`là của và các những với trong được thì mà này đó để khi nào gì tại như thế về`)
)

// bare has the Vietnamese words of muted without their accents. "ma" is not one of them, because it is the start of "ma trận".
var bare = func() map[string]bool {
	out := map[string]bool{}
	for w := range muted {
		out[fold(w)] = true
	}
	delete(out, "ma")
	return out
}()

// small has the words that can stand between two words of the question, as in "rank of a matrix".
var small = func() map[string]bool {
	out := set("mot cac nhung moi")
	maps.Copy(out, stops)
	maps.Copy(out, bare)
	return out
}()

func set(words string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(words) {
		out[w] = true
	}
	return out
}

// parse reads a question. It takes everything, and there is no wrong question.
func parse(q string) (terms []term) {
	if r := []rune(q); len(r) > maxQuery {
		q = string(r[:maxQuery])
	}
	add := func(t term) {
		if len(terms) < maxTerms && !slices.ContainsFunc(terms, func(o term) bool { return slices.EqualFunc(o.any, t.any, slices.Equal) }) {
			terms = append(terms, t)
		}
	}
	formula := func(tex string) {
		for _, n := range names(tex) {
			add(term{any: [][]string{{inMath + n}}})
		}
	}
	// An odd quote at the end has no partner.
	for i, part := range strings.Split(strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`).Replace(q), `"`) {
		switch {
		case i%2 == 1:
			if t := phrase(part); len(t.any) > 0 {
				add(t)
			}
		case strings.Contains(part, "$"):
			for j, piece := range strings.Split(part, "$") {
				if j%2 == 1 {
					formula(piece)
					continue
				}
				for _, t := range plain(piece) {
					add(t)
				}
			}
		case strings.ContainsAny(part, `\^{`):
			// This is TeX without dollar signs, perhaps with words around it.
			tex := ""
			for w := range strings.FieldsSeq(part) {
				if strings.ContainsAny(w, `\^_{}=+`) || len(w) == 1 || utf8.RuneCountInString(w) == 2 && !stops[w] {
					tex += " " + w
					continue
				}
				formula(tex)
				tex = ""
				for _, t := range plain(w) {
					add(t)
				}
			}
			formula(tex)
		default:
			for _, t := range plain(part) {
				add(t)
			}
		}
	}
	if slices.ContainsFunc(terms, func(t term) bool { return !t.stop }) {
		terms = slices.DeleteFunc(terms, func(t term) bool { return t.stop })
	}
	return terms
}

// plain makes a term from each word.
func plain(text string) (out []term) {
	for _, s := range cut(text) {
		if !s.word {
			continue
		}
		low := strings.ToLower(s.text)
		w := read(s.text)
		t := term{any: [][]string{{w.plain}}, stop: stops[low] || muted[w.exact], weak: bare[low]}
		if w.exact != "" {
			t.exact = []string{w.exact}
		}
		// The word can also be a name in a formula. A capital letter alone is another thing than the small one.
		flat := fold(low)
		if utf8.RuneCountInString(s.text) > 1 || s.text == low {
			t.any = append(t.any, []string{inMath + flat})
		}
		if utf8.RuneCountInString(s.text) > 1 || s.text != low {
			t.any = append(t.any, []string{inMath + capital + flat})
		}
		out = append(out, t)
	}
	return out
}

// phrase makes one term from words in quotes. Formulas between dollar signs can be in it.
func phrase(text string) term {
	var t term
	var row []string
	for i, part := range strings.Split(text, "$") {
		if i%2 == 1 {
			for _, n := range names(part) {
				row = append(row, inMath+n)
			}
			continue
		}
		for _, s := range cut(part) {
			if !s.word {
				continue
			}
			w := read(s.text)
			row = append(row, w.plain)
			if w.exact != "" {
				t.exact = append(t.exact, w.exact)
			}
		}
	}
	if len(row) > 0 {
		t.any = [][]string{row}
	}
	return t
}

// node is a condition for the index: some words one after the other, or a list of conditions.
type node struct {
	words []string
	op    string // "and" or "or"
	kids  []node
}

func one(words ...string) node { return node{words: words} }
func and(kids ...node) node    { return node{op: "and", kids: kids} }
func or(kids ...node) node     { return node{op: "or", kids: kids} }

// condition is what a text must have for a term. In a title, a name in a formula can be anywhere.
func (t term) condition(exact, title bool) node {
	mark := ""
	if title {
		mark = inTitle
	}
	if exact && len(t.exact) > 0 {
		var kids []node
		for _, w := range t.exact {
			kids = append(kids, one(mark+w))
		}
		if len(t.any[0]) > 1 {
			kids = append(kids, one(t.any[0]...))
		}
		return and(kids...)
	}
	var kids []node
	for _, words := range t.any {
		kids = append(kids, one(words...))
		if title {
			var all []node
			for _, w := range words {
				all = append(all, one(inTitle+w))
			}
			kids[len(kids)-1] = and(append(all, one(words...))...)
			if len(words) == 1 {
				kids[len(kids)-1] = all[0]
			}
		}
	}
	return or(kids...)
}

// sqlite writes the condition for FTS5.
func (n node) sqlite() string {
	if n.op == "" {
		return `"` + strings.Join(n.words, `" + "`) + `"`
	}
	return n.join(node.sqlite, " "+strings.ToUpper(n.op)+" ")
}

// postgres writes the condition as a tsquery.
func (n node) postgres() string {
	switch n.op {
	case "":
		return "'" + strings.Join(n.words, "' <-> '") + "'"
	case "and":
		return n.join(node.postgres, " & ")
	}
	return n.join(node.postgres, " | ")
}

func (n node) join(write func(node) string, between string) string {
	list := make([]string, len(n.kids))
	for i, k := range n.kids {
		list[i] = "(" + write(k) + ")"
	}
	return strings.Join(list, between)
}

// Match says how many words of the question each text has.
type Match string

// The steps of a search. The next one comes when the one before finds nothing.
const (
	All  Match = "all"  // all words
	Most Match = "most" // all words but one
	Some Match = "some" // at least one word
)

// conditions returns what the index must find for a step, the best condition first.
func conditions(terms []term, m Match) (out []node) {
	exact := slices.ContainsFunc(terms, func(t term) bool { return len(t.exact) > 0 })
	add := func(exact, title bool) {
		each := make([]node, len(terms))
		for i, t := range terms {
			each[i] = t.condition(exact, title)
		}
		switch m {
		case All:
			out = append(out, and(each...))
		case Most:
			var kids []node
			for i := range each {
				kids = append(kids, and(slices.Delete(slices.Clone(each), i, i+1)...))
			}
			out = append(out, or(kids...))
		case Some:
			out = append(out, or(each...))
		}
	}
	if exact {
		add(true, true)
		add(true, false)
	}
	add(false, true)
	add(false, false)
	return out
}

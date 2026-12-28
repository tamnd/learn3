package search

import (
	"html"
	"math"
	"slices"
	"strings"

	"github.com/tamnd/learn3/doc"
)

// The numbers of the order. A word in the title counts as some words in the text, and a word that comes again counts less each time. Words of the question that stand together are important, because a term of mathematics is often more than one word, and in Vietnamese nearly every word is.
const (
	titleWeight = 6.0
	again       = 1.2 // a higher number gives more to a word that comes again
	againMath   = 0.4 // the same for a name in a formula, because one formula often has a name some times
	byLength    = 0.6 // how much a long text loses
	together    = 0.8 // for each pair of words that stand together
	inTitles    = 1.5 // the same in a title
	wholeTitle  = 4.0 // the title is the question
	wholeRun    = 4.0 // all words of the question stand together
	weakWord    = 0.3 // how much a word as "cua" counts
	early       = 1.0 // a text with a title that starts with a word of the question is often about it
	titled      = 1.5 // a text with a title says more than an exercise or a remark
	otherAccent = 0.5 // the word is there with other accents
)

// facts is what the order needs from one text.
type facts struct {
	length int
	hits   []float64 // for each term, the number of its places
	exact  []bool
	start  int  // the words of the text before the first hit in it
	titled bool // there is a title
	pairs  int
	titles int // pairs in the title
	whole  bool
	run    bool // all terms, one after the other
}

// measure looks for the terms in a line of the index.
func measure(line string, terms []term) facts {
	f := facts{hits: make([]float64, len(terms)), exact: make([]bool, len(terms)), start: -1}
	part := 0               // the title, the text or the marks
	last := -1              // the term of the word before
	run := 0                // the terms one after the other, from the first one
	inside, matched := 0, 0 // the words of the title, and those that are in the question
	before := 0             // the words of the text up to here
	var tail []string       // the last words, for a phrase
	for w := range strings.SplitSeq(line, " ") {
		if w == border {
			part++
			last, run, tail = -1, 0, nil
			continue
		}
		if part == 2 {
			for i, t := range terms {
				f.exact[i] = f.exact[i] || slices.Contains(t.exact, w)
			}
			continue
		}
		f.length++
		tail = append(tail, w)
		found := -1
		for i, t := range terms {
			if t.ends(tail) {
				found = i
				// Two terms can have the same word. The one that follows the last one is better.
				if last >= 0 && i == last+1 {
					break
				}
			}
		}
		if part == 0 {
			inside++
		} else {
			before++
		}
		if found < 0 && last >= 0 && small[w] {
			if part == 0 {
				matched++
			}
			continue
		}
		if found >= 0 {
			if part == 0 {
				matched++
				f.hits[found] += titleWeight
			} else {
				f.hits[found]++
				if f.start < 0 {
					f.start = before - 1
				}
			}
			if last >= 0 && found == last+1 {
				if part == 0 {
					f.titles++
				} else {
					f.pairs++
				}
			}
		}
		switch {
		case found >= 0 && found == run:
			run++
		case found == 0:
			run = 1
		default:
			run = 0
		}
		f.run = f.run || run > 1 && run == len(terms)
		last = found
	}
	f.titled = inside > 0
	f.whole = inside > 0 && inside == matched && !slices.Contains(f.hits, 0)
	return f
}

// ends reports whether the words end with the term.
func (t term) ends(words []string) bool {
	for _, form := range t.any {
		if len(form) <= len(words) && slices.Equal(form, words[len(words)-len(form):]) {
			return true
		}
	}
	return false
}

// rank gives each line its points. All lines are the answers to one question.
func rank(lines []string, terms []term) []float64 {
	all, sum := make([]facts, len(lines)), 0
	in := make([]int, len(terms))
	for i, l := range lines {
		all[i] = measure(l, terms)
		sum += all[i].length
		for j, n := range all[i].hits {
			if n > 0 {
				in[j]++
			}
		}
	}
	mean := float64(max(sum, 1)) / float64(max(len(lines), 1))
	out := make([]float64, len(lines))
	for i, f := range all {
		long := 1 - byLength + byLength*float64(f.length)/mean
		for j, n := range f.hits {
			if n == 0 {
				continue
			}
			// A word that only some of the answers have says more.
			rare := 1 + math.Log(float64(len(lines)+1)/float64(in[j]+1))
			more := again
			if strings.HasPrefix(terms[j].any[0][0], inMath) {
				more = againMath
			}
			points := rare * n * (more + 1) / (n + more*long)
			if len(terms[j].exact) > 0 && !f.exact[j] {
				points *= otherAccent
			}
			if terms[j].weak {
				points *= weakWord
			}
			out[i] += points
		}
		// The second place where the words stand together says less than the first one.
		if n := len(terms) - 1; n > 0 {
			out[i] += together * math.Min(float64(f.pairs), 2*float64(n)) / long
			out[i] += inTitles * float64(min(f.titles, n))
		}
		if f.whole {
			out[i] += wholeTitle
		}
		if f.titled {
			out[i] += titled
			if f.start >= 0 {
				out[i] += early / (1 + float64(f.start)/4)
			}
		}
		if f.run {
			out[i] += wholeRun
		}
	}
	return out
}

// partWords is the number of words in the short part of a text that a result shows.
const partWords = 32

// part returns the place in a text where most words of the question are, as HTML. The words are in <mark>.
func part(mixed string, terms []term, formula doc.Math) string {
	list := pieces(mixed)
	found := make([]int, len(list)) // the term of each piece, from 1
	for _, strict := range []bool{true, false} {
		any := false
		var tail []string
		var at []int
		for i, p := range list {
			switch {
			case p.formula:
				for _, n := range p.names {
					tail = append(tail, inMath+n)
					at = append(at, i)
					for j, t := range terms {
						t.marks(tail, at, found, j+1)
					}
				}
			case p.word:
				tail = append(tail, p.read.plain)
				at = append(at, i)
				for j, t := range terms {
					// "hàng" is not the answer to "hạng", as long as the text has the right word too.
					if strict && len(t.any[0]) == 1 && len(t.exact) > 0 && t.exact[0] != p.read.exact {
						continue
					}
					t.marks(tail, at, found, j+1)
				}
			}
		}
		for _, n := range found {
			any = any || n > 0
		}
		if any {
			break
		}
	}
	lonely(list, found, terms)
	from, to := window(list, found)
	var b strings.Builder
	if from > 0 {
		b.WriteString("… ")
	}
	open := false
	mark := func(on bool) {
		if on != open {
			if open = on; on {
				b.WriteString("<mark>")
			} else {
				b.WriteString("</mark>")
			}
		}
	}
	for i := from; i < to; i++ {
		p := list[i]
		switch {
		case p.formula:
			mark(found[i] > 0)
			b.WriteString(show(p.text, formula))
		case p.word:
			mark(found[i] > 0)
			b.WriteString(html.EscapeString(p.text))
		default:
			// The space between two words of the question is a part of the mark.
			if i == from || i+1 == to || found[i-1] == 0 || found[i+1] == 0 || strings.TrimSpace(p.text) != "" {
				mark(false)
			}
			if i == from {
				p.text = strings.TrimLeft(p.text, " \n.,;:)")
			}
			b.WriteString(html.EscapeString(strings.ReplaceAll(p.text, "\n", " ")))
		}
	}
	mark(false)
	if to < len(list) {
		return strings.TrimRight(b.String(), " ") + " …"
	}
	return strings.TrimSpace(b.String())
}

// lonely takes the mark away from a word as "cua" that stands alone, because it is in nearly every sentence. Between other marks it stays.
func lonely(list []piece, found []int, terms []term) {
	if !slices.ContainsFunc(found, func(n int) bool { return n > 0 && !terms[n-1].weak }) {
		return
	}
	near := func(i, step int) bool {
		for i += step; i >= 0 && i < len(list); i += step {
			if list[i].word || list[i].formula {
				return found[i] > 0 && !terms[found[i]-1].weak
			}
		}
		return false
	}
	alone := []int{}
	for i, n := range found {
		if n > 0 && terms[n-1].weak && !near(i, -1) && !near(i, 1) {
			alone = append(alone, i)
		}
	}
	for _, i := range alone {
		found[i] = 0
	}
}

// marks notes the pieces of a term that ends here.
func (t term) marks(tail []string, at, found []int, n int) {
	for _, form := range t.any {
		if len(form) <= len(tail) && slices.Equal(form, tail[len(tail)-len(form):]) {
			for _, i := range at[len(at)-len(form):] {
				if found[i] == 0 {
					found[i] = n
				}
			}
		}
	}
}

func show(tex string, formula doc.Math) string {
	if formula != nil {
		if out, err := formula.MathML(tex, false); err == nil {
			return out
		}
	}
	return `<code class="tex">` + html.EscapeString(strings.TrimSpace(tex)) + "</code>"
}

// window returns the best place for the short part: the one with the most terms, then with the most marks, then the first one. It begins at the start of a sentence when one is near.
func window(list []piece, found []int) (from, to int) {
	size := func(p piece) int {
		if p.formula {
			return min(partWords/2, 1+len(p.names)/3)
		}
		if p.word {
			return 1
		}
		return 0
	}
	best, count, right, marks := -1, map[int]int{}, 0, 0
	words := 0
	for left := range list {
		for right < len(list) && (words == 0 || words+size(list[right]) <= partWords) {
			words += size(list[right])
			if n := found[right]; n > 0 {
				count[n]++
				marks++
			}
			right++
		}
		if points := 100*len(count) + min(marks, 99); points > best {
			best, from = points, left
		}
		if right == len(list) && best >= 0 && left > from {
			break
		}
		words -= size(list[left])
		if n := found[left]; n > 0 {
			marks--
			if count[n]--; count[n] == 0 {
				delete(count, n)
			}
		}
	}
	// The first window with all marks ends at the last mark. Some words before the first mark make it easier to read.
	first := from
	for first < len(list) && found[first] == 0 {
		first++
	}
	if first < len(list) {
		start, back := first, 0
		for i := first - 1; i >= 0 && back < partWords/3; i-- {
			back += size(list[i])
			start = i
			if !list[i].formula && !list[i].word && strings.ContainsAny(list[i].text, ".?!\n") {
				break
			}
		}
		from = start
	}
	words = 0
	for to = from; to < len(list) && (words == 0 || words+size(list[to]) <= partWords); to++ {
		words += size(list[to])
	}
	return from, to
}

// piece is a word, a formula, or what is between them.
type piece struct {
	text    string
	formula bool
	word    bool
	names   []string // of a formula
	read    word
}

func pieces(mixed string) (out []piece) {
	for part, formula := range doc.Parts(mixed) {
		if formula {
			out = append(out, piece{text: part, formula: true, names: names(part)})
			continue
		}
		for _, s := range cut(part) {
			p := piece{text: s.text, word: s.word}
			if s.word {
				p.read = read(s.text)
			}
			out = append(out, p)
		}
	}
	return out
}

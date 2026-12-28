package search

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
)

// The index has one line of words for each text, and it is the same in both databases. Its parts are the title, the text and the marks, with the word "§" between them:
//
//	kernel of a linear map § the kernel of §°t is § ¶kernel ¶linear ¶map §§p §§a12
//
// A word is there in small letters, without accents and without the ending of a plural. A name in a formula has a "§" before it, and one with a capital letter has "§°". The marks are:
//
//	¶rank     the word is in the title
//	hạng      a word as the author wrote it, when it has accents
//	§§p       everybody can read the text
//	§§a12     the author
//	§§s34     the space that can read the text
//	§§b5      the build of the books
//
// So one question to the index finds the words and leaves out the texts that the viewer cannot read.
const (
	border   = "§"
	inMath   = "§"
	capital  = "°"
	inTitle  = "¶"
	isPublic = "§§p"
)

func byAuthor(x id.ID) string { return "§§a" + strconv.FormatInt(int64(x), 10) }
func inSpace(x id.ID) string  { return "§§s" + strconv.FormatInt(int64(x), 10) }
func inBuild(n int64) string  { return "§§b" + strconv.FormatInt(n, 10) }

// version is the version of the words. A new number makes the index again.
const version = 1

// maxWord is the number of letters of a word in the index.
const maxWord = 64

// word is a word of a text.
type word struct {
	plain string // for the index
	exact string // with its accents, or empty when it has none
}

// line makes the words of a text for the index.
func line(x access.Text, scope ...string) string {
	var b, marks strings.Builder
	seen := map[string]bool{}
	mark := func(s string) {
		if !seen[s] {
			seen[s] = true
			marks.WriteByte(' ')
			marks.WriteString(s)
		}
	}
	add := func(text string, title bool) {
		for w := range all(text) {
			b.WriteString(w.plain)
			b.WriteByte(' ')
			if title {
				mark(inTitle + w.plain)
			}
			if w.exact != "" {
				mark(w.exact)
				if title {
					mark(inTitle + w.exact)
				}
			}
		}
		b.WriteString(border)
	}
	add(x.Title, true)
	b.WriteByte(' ')
	add(x.Body, false)
	for _, s := range scope {
		mark(s)
	}
	return b.String() + marks.String()
}

// scopes returns the marks of the people who can read a text.
func scopes(x access.Text) []string {
	out := []string{byAuthor(x.Author)}
	switch x.Level {
	case access.Public:
		out = append(out, isPublic)
	case access.Space:
		out = append(out, inSpace(x.Space))
	}
	return out
}

// all gives the words and the names in the formulas of a text from doc.Mixed.
func all(mixed string) func(yield func(word) bool) {
	return func(yield func(word) bool) {
		for part, formula := range doc.Parts(mixed) {
			if formula {
				for _, n := range names(part) {
					if !yield(word{plain: inMath + n}) {
						return
					}
				}
				continue
			}
			for _, s := range cut(part) {
				if s.word && !yield(read(s.text)) {
					return
				}
			}
		}
	}
}

// span is a word of a text, or what is between two words.
type span struct {
	text string
	word bool
}

// cut divides a text into its words and the rest. All spans together are the text.
func cut(text string) (out []span) {
	start, length, in := 0, 0, false
	end := func(at int, next bool) {
		if at > start {
			out = append(out, span{text[start:at], in})
		}
		start, length, in = at, 0, next
	}
	for i, r := range text {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana): // no spaces between the words, so each sign is a word
			end(i, true)
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.Is(unicode.Mn, r) && in:
			if !in || length == maxWord || start < i && alone(text[start:i]) {
				end(i, true)
			}
		case in:
			end(i, false)
		}
		length++
	}
	end(len(text), false)
	for i := 2; i < len(out); i++ { // the end of "Zorn's" is no word
		if (out[i].text == "s") && out[i-2].word && (out[i-1].text == "'" || out[i-1].text == "’") {
			out[i].word = false
		}
	}
	return out
}

func alone(s string) bool {
	for _, r := range s {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
	}
	return false
}

// read makes the forms of a word.
func read(s string) word {
	low := strings.ToLower(s)
	if ascii(low) {
		return word{plain: single(low)}
	}
	flat := fold(low)
	w := word{plain: single(flat)}
	if exact := tone(low); exact != flat {
		w.exact = exact
	}
	return w
}

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

var letters = strings.NewReplacer("đ", "d", "ð", "d", "ø", "o", "ł", "l", "ı", "i", "ß", "ss", "æ", "ae", "œ", "oe", "ς", "σ")

// fold takes the accents away from a word in small letters.
func fold(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFKD.String(s))
	return letters.Replace(strings.ToLower(s))
}

// tone gives a Vietnamese word one place for its tone. People write both "hoà" and "hòa".
func tone(s string) string {
	d := []rune(norm.NFD.String(s))
	n := len(d)
	if n >= 3 && strings.ContainsRune("\u0300\u0301\u0303\u0309\u0323", d[n-1]) && strings.ContainsRune("aey", d[n-2]) && strings.ContainsRune("ou", d[n-3]) {
		d[n-2], d[n-1] = d[n-1], d[n-2]
	}
	return norm.NFC.String(string(d))
}

// plurals has the words from Latin and Greek, and the ones that only look like a plural.
var plurals = map[string]string{
	"matrices": "matrix", "vertices": "vertex", "indices": "index", "simplices": "simplex", "appendices": "appendix", "cortices": "cortex", "directrices": "directrix",
	"bases": "basis", "hypotheses": "hypothesis", "analyses": "analysis", "syntheses": "synthesis", "parentheses": "parenthesis", "ellipses": "ellipse", "axes": "axis", "crises": "crisis", "theses": "thesis",
	"criteria": "criterion", "automata": "automaton", "polyhedra": "polyhedron", "tetrahedra": "tetrahedron", "phenomena": "phenomenon", "lemmata": "lemma", "schemata": "schema", "stigmata": "stigma",
	"maxima": "maximum", "minima": "minimum", "extrema": "extremum", "suprema": "supremum", "infima": "infimum", "optima": "optimum", "spectra": "spectrum", "continua": "continuum", "quanta": "quantum", "momenta": "momentum", "media": "medium",
	"loci": "locus", "radii": "radius", "foci": "focus", "moduli": "modulus", "calculi": "calculus", "annuli": "annulus", "tori": "torus", "nuclei": "nucleus", "stimuli": "stimulus",
	"genera": "genus", "formulae": "formula", "children": "child", "halves": "half", "leaves": "leaf", "knives": "knife",
	"series": "series", "species": "species", "lens": "lens", "lenses": "lens", "always": "always", "perhaps": "perhaps", "towards": "towards",
	"stokes": "stokes",
}

// single takes the ending of an English plural away. A stronger rule would make one word of "normal" and "normalizer".
func single(s string) string {
	n := len(s)
	if n < 4 {
		return s
	}
	if one, ok := plurals[s]; ok {
		return one
	}
	if s[n-1] != 's' || !ascii(s) {
		return s
	}
	switch s[n-2] {
	case 's', 'u', 'i', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return s
	}
	for _, e := range [...][2]string{{"ies", "y"}, {"sses", "ss"}, {"shes", "sh"}, {"ches", "ch"}, {"xes", "x"}} {
		if n > len(e[0])+1 && strings.HasSuffix(s, e[0]) {
			return s[:n-len(e[0])] + e[1]
		}
	}
	return s[:n-1]
}

// Commands of TeX that say how a formula looks and not what it is.
var looks = map[string]bool{}

func init() {
	for s := range strings.FieldsSeq(`left right middle big Big bigg Bigg bigl bigr Bigl Bigr biggl biggr Biggl Biggr quad qquad
		displaystyle textstyle scriptstyle scriptscriptstyle limits nolimits nonumber notag begin end label tag color hspace vspace
		phantom hphantom vphantom mathstrut strut cdot cdots ldots dots vdots ddots mathop mathrel mathbin mathord mathopen mathclose
		frac dfrac tfrac cfrac lbrace rbrace langle rangle lvert rvert lVert rVert hline cr text textrm textbf textit textsf mbox
		mathrm mathbf mathit mathsf mathbb mathcal mathfrak mathscr mathtt boldsymbol bm operatorname`) {
		looks[s] = true
	}
}

// fonts are the commands whose argument is one name, as in \operatorname{rank}.
var fonts = map[string]bool{"operatorname": true, "mathrm": true, "mathbf": true, "mathsf": true, "mathit": true, "mathtt": true, "text": true, "textrm": true, "textbf": true, "textit": true, "textsf": true, "mbox": true}

// names returns the names, the letters and the numbers of a formula in their order. The commands \R and \mathbb{R} are both the letter "R", and so is a bold one.
func names(tex string) (out []string) {
	add := func(s string) {
		if s == "" {
			return
		}
		low := fold(strings.ToLower(s))
		if first := []rune(s)[0]; unicode.IsUpper(first) {
			low = capital + low
		}
		out = append(out, low)
	}
	for i := 0; i < len(tex); {
		c := tex[i]
		switch {
		case c == '\\':
			j := i + 1
			for j < len(tex) && letter(tex[j]) {
				j++
			}
			name := tex[i+1 : j]
			if j == i+1 {
				j++ // as "\," and "\\"
			}
			i = j
			if name == "begin" || name == "end" {
				_, i = argument(tex, i)
				continue
			}
			if fonts[name] {
				var arg string
				arg, i = argument(tex, i)
				for k, part := range strings.Split(strings.ReplaceAll(arg, `\$`, "$"), "$") {
					if k%2 == 1 || strings.Contains(part, `\`) {
						out = append(out, names(part)...)
						continue
					}
					for _, s := range cut(part) {
						if s.word {
							add(clip(s.text))
						}
					}
				}
				continue
			}
			if !looks[name] {
				add(clip(name))
			}
		case letter(c):
			add(tex[i : i+1])
			i++
		case c >= '0' && c <= '9':
			j := i + 1
			for j < len(tex) && tex[j] >= '0' && tex[j] <= '9' {
				j++
			}
			add(clip(tex[i:j]))
			i = j
		case c >= 0x80:
			r := []rune(tex[i:min(len(tex), i+4)])[0]
			if unicode.IsLetter(r) {
				add(string(r))
			}
			i += max(1, len(string(r)))
		default:
			i++
		}
	}
	return out
}

func letter(c byte) bool { return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' }

func clip(s string) string {
	if r := []rune(s); len(r) > maxWord {
		return string(r[:maxWord])
	}
	return s
}

// argument returns the argument of a command: a part between braces, or nothing. The second result is the place behind it.
func argument(tex string, i int) (string, int) {
	start := i
	for start < len(tex) && tex[start] == ' ' {
		start++
	}
	if start == len(tex) || tex[start] != '{' {
		return "", i
	}
	depth := 0
	for j := start; j < len(tex); j++ {
		switch tex[j] {
		case '\\':
			j++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return tex[start+1 : j], j + 1
			}
		}
	}
	return tex[start+1:], len(tex)
}

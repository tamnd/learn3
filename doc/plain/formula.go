package plain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// lines returns a formula that stands alone. Each row of an aligned formula is a line.
func lines(n *html.Node) []string {
	core := alone(n)
	if core.Data != "mtable" {
		return []string{formula(n)}
	}
	var list []string
	for _, row := range elements(core) {
		var b strings.Builder
		for _, cell := range elements(row) {
			join(&b, side(elements(cell), false))
		}
		list = append(list, tidy(b.String()))
	}
	return list
}

// alone goes down while an element has one element in it.
func alone(n *html.Node) *html.Node {
	for {
		list := elements(n)
		if n.Data == "semantics" && len(list) > 0 {
			list = list[:1]
		}
		if len(list) != 1 {
			return n
		}
		switch n.Data {
		case "math", "semantics", "mrow", "mstyle", "mpadded":
			n = list[0]
		default:
			return n
		}
	}
}

// formula writes MathML in one line, as "∑_(i=1)^n xᵢ²".
func formula(n *html.Node) string { return tidy(term(n, false)) }

func tidy(s string) string { return strings.Join(strings.Fields(safe(s)), " ") }

func elements(n *html.Node) (list []*html.Node) {
	for c := range n.ChildNodes() {
		if c.Type == html.ElementNode {
			list = append(list, c)
		}
	}
	return list
}

// term writes one element. In a script, narrow leaves out the spaces around the operators.
func term(n *html.Node, narrow bool) string {
	kids := elements(n)
	kid := func(i int, narrow bool) string {
		if i >= len(kids) {
			return ""
		}
		return strings.TrimSpace(term(kids[i], narrow))
	}
	switch n.Data {
	case "mi", "mn", "mtext", "ms":
		return strings.ReplaceAll(words(n), "\u00a0", " ")
	case "mo":
		return operator(n, narrow)
	case "mspace":
		if w := value(n, "width"); w == "" || strings.HasPrefix(w, "0em") || narrow {
			return ""
		}
		return " "
	case "mphantom", "annotation", "annotation-xml", "none", "mprescripts":
		return ""
	case "semantics":
		return kid(0, narrow)
	case "mfrac":
		if t := value(n, "linethickness"); t == "0" || t == "0px" {
			return kid(0, narrow) + " choose " + kid(1, narrow)
		}
		return group(kid(0, narrow)) + "/" + group(kid(1, narrow))
	case "msqrt":
		return "√" + group(tidy(side(kids, narrow)))
	case "mroot":
		return up(kid(1, true)) + "√" + group(kid(0, narrow))
	case "msub", "munder":
		return large(kids, under(kid(0, narrow), kid(1, true)))
	case "msup", "mover":
		return large(kids, over(kid(0, narrow), kid(1, true)))
	case "msubsup", "munderover":
		return large(kids, over(under(kid(0, narrow), kid(1, true)), kid(2, true)))
	case "mmultiscripts":
		return scripts(kids, narrow)
	case "mtable":
		var rows []string
		for _, r := range kids {
			var cells []string
			for _, c := range elements(r) {
				if s := tidy(side(elements(c), narrow)); s != "" {
					cells = append(cells, s)
				}
			}
			rows = append(rows, strings.Join(cells, ", "))
		}
		return strings.Join(rows, "; ")
	}
	if strings.Contains(value(n, "class"), "tex-over") {
		return over(tidy(side(kids, narrow)), "¯")
	}
	return side(kids, narrow)
}

// side writes elements that stand next to each other.
func side(kids []*html.Node, narrow bool) string {
	var b strings.Builder
	for i, k := range kids {
		s := term(k, narrow)
		if k.Data == "mfrac" && value(k, "linethickness") != "0" && (i > 0 && !opens(kids[i-1]) || i+1 < len(kids) && !opens(kids[i+1])) {
			s = "(" + s + ")" // 1/2 x can be read as 1/(2x)
		}
		join(&b, s)
	}
	return b.String()
}

// opens says that an element ends the thing before it, so that a fraction next to it is clear.
func opens(n *html.Node) bool { return n.Data == "mo" || n.Data == "mspace" || n.Data == "mtext" }

// join adds a text. A script that is one letter needs a space before the next letter.
func join(b *strings.Builder, s string) {
	old := b.String()
	if r, _ := utf8.DecodeRuneInString(s); s != "" && letter(r) {
		last, n := utf8.DecodeLastRuneInString(old)
		if old = old[:len(old)-n]; letter(last) && (strings.HasSuffix(old, "^") || strings.HasSuffix(old, "_")) {
			b.WriteByte(' ')
		}
	}
	b.WriteString(s)
}

func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

const (
	big     = "∑∏∐∫∬∭∮⋃⋂⋁⋀⨁⨂⨆⨄⨀"
	noSpace = "∀∃∄∇∂¬√∞∅′″‴°%!/\\|‖∥#&*…⋯⋮⋱\u2061\u2062\u2063\u2064"
)

func operator(n *html.Node, narrow bool) string {
	s := strings.TrimSpace(words(n))
	r, size := utf8.DecodeRuneInString(s)
	switch {
	case s == "":
		return ""
	case strings.ContainsRune("\u2061\u2062\u2063\u2064", r):
		return ""
	case narrow:
		return s
	case size == len(s) && strings.ContainsRune(big, r):
		return " " + s + " "
	case s == ",", s == ";", s == ":" && value(n, "lspace") == "": // the last one is \colon
		return s + " "
	case value(n, "form") == "prefix", value(n, "form") == "postfix", value(n, "stretchy") == "true":
		return s
	case size == len(s) && strings.ContainsRune(noSpace, r) && value(n, "lspace") == "":
		return s
	case size == len(s) && !unicode.In(r, unicode.Sm, unicode.So) && !strings.ContainsRune("-:=·∗", r):
		return s // brackets, and signs of the text
	}
	if value(n, "lspace") != "0" {
		s = " " + s
	}
	if value(n, "rspace") != "0" {
		s += " "
	}
	return s
}

// large puts spaces around a sum, an integral and the like with their limits.
func large(kids []*html.Node, s string) string {
	if len(kids) > 0 {
		if core := alone(kids[0]); core.Data == "mo" && strings.ContainsAny(words(core), big) {
			return " " + s + " "
		}
	}
	return s
}

// group puts brackets around a text that has more than one part.
func group(s string) string {
	if s == "" || one(s) {
		return s
	}
	return "(" + s + ")"
}

// one says that a text is one part: a number, a letter with its scripts, a word, or something in brackets.
func one(s string) bool {
	if number(s) || closed(s) {
		return true
	}
	letters := 0
	for _, r := range s {
		switch {
		case unicode.IsMark(r), strings.ContainsRune("′″‴∞∅*†⊤⊥", r), strings.ContainsRune(ups+downs, r):
		case unicode.IsLetter(r), unicode.In(r, unicode.Nd):
			letters++
		default:
			return false
		}
	}
	return letters <= 1 || !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) || unicode.IsMark(r) }) && len(s) > 2
}

func number(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
}

// closed says that a text starts with a bracket that ends at its end.
func closed(s string) bool {
	depth := 0
	for i, r := range s {
		switch {
		case strings.ContainsRune("([{⟨⌊⌈", r):
			depth++
		case strings.ContainsRune(")]}⟩⌋⌉", r):
			depth--
		}
		if depth <= 0 {
			return i > 0 && depth == 0 && i+utf8.RuneLen(r) == len(s)
		}
	}
	return false
}

const (
	raised = "0123456789+-−=()nikmT"
	ups    = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁻⁼⁽⁾ⁿⁱᵏᵐᵀ"
	lower  = "0123456789+-−=()nijkm"
	downs  = "₀₁₂₃₄₅₆₇₈₉₊₋₋₌₍₎ₙᵢⱼₖₘ"
)

// small writes a text with small letters. It says no when one of them has no small form.
func small(s, from, to string) (string, bool) {
	small := []rune(to)
	var b strings.Builder
	for _, r := range s {
		i := strings.IndexRune(from, r)
		if i < 0 {
			return "", false
		}
		b.WriteRune(small[utf8.RuneCountInString(from[:i])])
	}
	return b.String(), true
}

func up(s string) string {
	if t, ok := small(s, raised, ups); ok {
		return t
	}
	if strings.Trim(s, "′″‴*") == "" {
		return s
	}
	return "^" + script(s)
}

func down(s string) string {
	if t, ok := small(s, lower, downs); ok {
		return t
	}
	return "_" + script(s)
}

func script(s string) string {
	if utf8.RuneCountInString(s) == 1 || closed(s) && s[0] == '(' {
		return s
	}
	return "(" + s + ")"
}

// accents has the mark on a letter for each sign that stands over it.
var accents = map[string]rune{
	"¯": '\u0304', "‾": '\u0304', "ˉ": '\u0304', "―": '\u0304', "_": '\u0304', "^": '\u0302', "ˆ": '\u0302', "~": '\u0303', "˜": '\u0303', "∼": '\u0303',
	"˙": '\u0307', "¨": '\u0308', "→": '\u20d7', "⃗": '\u20d7', "ˇ": '\u030c', "˘": '\u0306', "´": '\u0301', "`": '\u0300', "˚": '\u030a',
}

func over(base, sign string) string {
	switch sign {
	case "":
		return base
	case "⏞", "⎴":
		return base
	}
	mark, ok := accents[sign]
	if !ok {
		return power(base) + up(sign)
	}
	if n := length(base); n == 1 {
		return base + string(mark)
	} else if mark != '\u0304' {
		return group(base) + "^" + sign
	}
	// A line over many letters is a line over each of them.
	var b strings.Builder
	for _, r := range base {
		b.WriteRune(r)
		if !unicode.IsMark(r) {
			b.WriteRune('\u0305')
		}
	}
	return b.String()
}

func under(base, sign string) string {
	switch sign {
	case "", "⏟", "⎵":
		return base
	case "_", "¯", "‾", "―", "̲":
		var b strings.Builder
		for _, r := range base {
			b.WriteRune(r)
			b.WriteRune('\u0332')
		}
		return b.String()
	}
	return power(base) + down(sign)
}

// power is the base of a script. A sign or a word needs no brackets.
func power(s string) string {
	if utf8.RuneCountInString(s) <= 1 || !strings.ContainsAny(s, " +−-/=√") || closed(s) {
		return s
	}
	if strings.HasPrefix(s, "_") || strings.HasPrefix(s, "^") {
		return s
	}
	if i := strings.IndexAny(s, "_^"); i > 0 && closed(s[i+1:]) {
		return s // it has a script already, as in ∑_(i=1)
	}
	return "(" + s + ")"
}

func scripts(kids []*html.Node, narrow bool) string {
	if len(kids) == 0 {
		return ""
	}
	var before, after strings.Builder
	b := &after
	for i := 1; i < len(kids); {
		if kids[i].Data == "mprescripts" {
			b = &before
			i++
			continue
		}
		if s := strings.TrimSpace(term(kids[i], true)); s != "" {
			b.WriteString(down(s))
		}
		if i+1 < len(kids) && kids[i+1].Data != "mprescripts" {
			if s := strings.TrimSpace(term(kids[i+1], true)); s != "" {
				b.WriteString(up(s))
			}
			i++
		}
		i++
	}
	return before.String() + power(strings.TrimSpace(term(kids[0], narrow))) + after.String()
}

// Package mathml turns TeX into MathML for the package doc, with the macros of a subject.
package mathml

import (
	"errors"
	"fmt"
	"html"
	"maps"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/polestorm/gomathgo/formula"

	"github.com/tamnd/learn3/doc"
)

// Math converts formulas. It can be used by many goroutines.
type Math struct {
	macros map[string]string
}

var _ doc.Math = (*Math)(nil)

var macroName = regexp.MustCompile(`^\\[A-Za-z]+$`)

// common has commands of LaTeX and its packages that the library does not know, with TeX that looks the same.
var common = map[string]string{
	`\lhd`:         `\vartriangleleft`,
	`\nVdash`:      `\not\Vdash`,
	`\restriction`: `\upharpoonright`,
	`\rhd`:         `\vartriangleright`,
	`\varinjlim`:   `\mathop{\underrightarrow{\lim}}`,
	`\varprojlim`:  `\mathop{\underleftarrow{\lim}}`,
}

// New returns a converter with macros, as `\rank` for `\operatorname{rank}`. A macro has no arguments.
func New(macros map[string]string) (*Math, error) {
	m := &Math{macros: maps.Clone(common)}
	for name, tex := range macros {
		if !macroName.MatchString(name) {
			return nil, fmt.Errorf("mathml: the macro %q is not a backslash and letters", name)
		}
		if strings.Contains(tex, "#") {
			return nil, fmt.Errorf("mathml: the macro %s has an argument", name)
		}
		m.macros[name] = tex
	}
	return m, nil
}

// MathML converts one formula. The result has the source in it, so a copy of the formula gives TeX.
func (m *Math) MathML(tex string, display bool) (string, error) {
	src, places := m.expand(tex)
	out, err := formula.MathML(src, formula.Options{Display: display})
	if err != nil {
		return "", place(err, src, tex, places)
	}
	return annotate(classes(closing.ReplaceAllString(string(out), "$1<mrow>$2</mrow>")), strings.TrimSpace(tex)), nil
}

var (
	inline = regexp.MustCompile(` style="([^"]*)"`)

	// classOf has the class for each declaration that the library writes. The rules are in mathfont.CSS. A declaration that belongs to the rule of another one has no class.
	classOf = map[string]string{
		"text-align:left":            "tex-left",
		"justify-items:start":        "",
		"text-align:right":           "tex-right",
		"justify-items:end":          "",
		"padding-left:0":             "tex-close-left",
		"padding-right:0":            "tex-close-right",
		"border:0.06em solid":        "tex-box",
		"padding:0.2em":              "",
		"border-top:0.05em solid":    "tex-over",
		"padding-top:0.1em":          "",
		"border-left:0.04em solid":   "tex-line-left",
		"padding-left:0.4em":         "",
		"border-right:0.04em solid":  "tex-line-right",
		"padding-right:0.4em":        "",
		"border-top:0.04em solid":    "tex-line-top",
		"padding-top:0.5ex":          "",
		"border-bottom:0.04em solid": "tex-line-bottom",
		"padding-bottom:0.5ex":       "",
		"margin-left:-0.1667em":      "tex-back-3",
		"margin-left:-0.2222em":      "tex-back-4",
		"margin-left:-0.2778em":      "tex-back-5",
		"background:linear-gradient(to top left,transparent calc(50% - 0.03em),currentColor calc(50% - 0.03em),currentColor calc(50% + 0.03em),transparent calc(50% + 0.03em))": "tex-cancel",
	}
)

// classes replaces the attribute style by classes. A page with a strict policy lets no style attribute work.
func classes(out string) string {
	return inline.ReplaceAllStringFunc(out, func(attr string) string {
		var names []string
		for d := range strings.SplitSeq(inline.FindStringSubmatch(attr)[1], ";") {
			if name := classOf[d]; name != "" {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			return ""
		}
		return ` class="` + strings.Join(names, " ") + `"`
	})
}

// closing finds a bracket with a size of its own that has an exponent or an index, as in \Big(x\Big)^2. Chromium does not make such a bracket larger when it is the direct base, but it does so in an mrow.
var closing = regexp.MustCompile(`(<m(?:sup|sub|subsup)>)(<mo stretchy="true" [^>]*minsize="[^>]*>[^<]*</mo>)`)

// annotate puts the formula and its source in a <semantics> element.
func annotate(out, tex string) string {
	i := strings.IndexByte(out, '>') + 1
	body, ok := strings.CutSuffix(strings.TrimSpace(out), "</math>")
	if i == 0 || !ok || i > len(body) {
		return out
	}
	return out[:i] + "<semantics><mrow>" + body[i:] + `</mrow><annotation encoding="application/x-tex">` + html.EscapeString(tex) + "</annotation></semantics></math>"
}

// span is a macro in the source and the place of its TeX in the result.
type span struct{ from, to, start, end int }

// expand replaces each macro once. It does not look for macros in the result, so a text cannot grow without end.
func (m *Math) expand(tex string) (string, []span) {
	if !strings.Contains(tex, `\`) {
		return tex, nil
	}
	var b strings.Builder
	var spans []span
	var ends []int // the closing braces of \substack
	var last byte  // the last character that is not a space
	replace := func(from, to int, by string) {
		spans = append(spans, span{from, to, b.Len(), b.Len() + len(by)})
		b.WriteString(by)
	}
	for i := 0; i < len(tex); {
		if len(ends) > 0 && i == ends[len(ends)-1] {
			ends = ends[:len(ends)-1]
			replace(i, i+1, `\end{smallmatrix}}`)
			last = '}'
			i++
			continue
		}
		if tex[i] != '\\' {
			if tex[i] != ' ' && tex[i] != '\n' {
				last = tex[i]
			}
			b.WriteByte(tex[i])
			i++
			continue
		}
		j := i + 1
		for j < len(tex) && (tex[j]|0x20 >= 'a' && tex[j]|0x20 <= 'z') {
			j++
		}
		if j == i+1 {
			j = min(i+2, len(tex))
		}
		name := tex[i:j]
		if name == `\substack` {
			if open, end := group(tex, j); end > 0 {
				replace(i, open+1, `{\begin{smallmatrix}`)
				ends = append(ends, end)
				last = '}'
				i = open + 1
				continue
			}
		}
		if name == `\dots` && operator(tex[j:]) {
			replace(i, j, `\cdots`)
		} else if r, ok := m.macros[name]; ok {
			// After ^ and _ the macro is one argument. In other places braces would take away the space around an operator.
			if last == '^' || last == '_' || argument(tex[:i]) {
				r = "{" + r + "}"
			}
			replace(i, j, r)
		} else {
			b.WriteString(name)
		}
		last = name[len(name)-1]
		i = j
	}
	return b.String(), spans
}

// operators has the commands for operators and relations that can stand after dots.
var operators = func() map[string]bool {
	set := map[string]bool{}
	for name := range strings.FieldsSeq(`
		dotsb not mathbin mathrel
		cdot times div ast star circ bullet pm mp cap cup sqcap sqcup uplus wedge vee land lor setminus smallsetminus oplus ominus otimes odot boxplus boxtimes amalg wr rtimes ltimes
		le lt leq leqslant ll ge gt geq geqslant gg ne neq equiv cong sim simeq approx asymp propto mid nmid parallel perp in ni notin models vdash prec preceq succ succeq coloneqq
		subset subseteq subseteqq subsetneq subsetneqq supset supseteq supseteqq supsetneq supsetneqq nsubseteq nsupseteq sqsubseteq sqsupseteq vartriangleleft trianglelefteq lhd unlhd
		to gets mapsto longmapsto iff implies impliedby leftarrow rightarrow leftrightarrow Leftarrow Rightarrow Leftrightarrow longleftarrow longrightarrow longleftrightarrow
		Longleftarrow Longrightarrow Longleftrightarrow xleftarrow xrightarrow hookrightarrow twoheadrightarrow`) {
		set[`\`+name] = true
	}
	return set
}()

// operator reports whether a text starts with an operator or a relation. The dots before it are at its height, as in x_1 + \dots + x_n, and before a comma or a bracket they are on the line. This is the rule of amsmath.
func operator(tex string) bool {
	tex = strings.TrimLeft(tex, " \n\t")
	if tex == "" || tex[0] != '\\' {
		return tex != "" && strings.IndexByte("-+*/=<>:", tex[0]) >= 0
	}
	end := 1
	for end < len(tex) && (tex[end]|0x20 >= 'a' && tex[end]|0x20 <= 'z') {
		end++
	}
	return operators[tex[:end]]
}

// group finds the braces of the argument that starts at i.
func group(tex string, i int) (open, end int) {
	for i < len(tex) && (tex[i] == ' ' || tex[i] == '\n') {
		i++
	}
	if i == len(tex) || tex[i] != '{' {
		return 0, 0
	}
	depth := 0
	for j := i; j < len(tex); j++ {
		switch tex[j] {
		case '\\':
			j++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i, j
			}
		}
	}
	return 0, 0
}

var takesArgument = regexp.MustCompile(`\\(?:[dt]?frac|[dt]?binom|sqrt|hat|bar|tilde|vec|dot|ddot|widehat|widetilde|overline|underline|mathbb|mathcal|mathbf|mathrm|mathfrak|boldsymbol)\s*(?:\{[^{}]*\}|[^\\{}\s])?\s*$`)

// argument reports whether the next thing after s is an argument with no braces, as in \hat\alpha.
func argument(s string) bool { return takesArgument.MatchString(s[max(0, len(s)-80):]) }

// place moves an error from the text with replaced macros to the source.
func place(err error, src, tex string, spans []span) error {
	e, ok := errors.AsType[*formula.Error](err)
	if !ok {
		return err
	}
	at := 0
	for line := 1; line < e.Line; line++ {
		at += strings.IndexByte(src[at:], '\n') + 1
	}
	for col := 1; col < e.Column && at < len(src); col++ {
		_, size := utf8.DecodeRuneInString(src[at:])
		at += size
	}
	moved := at
	for _, s := range spans {
		if at >= s.end {
			moved = at - s.end + s.to
		} else if at >= s.start {
			moved = s.from
		}
	}
	before := tex[:min(moved, len(tex))]
	nl := strings.LastIndexByte(before, '\n')
	return &doc.MathError{
		Line:    strings.Count(before, "\n") + 1,
		Column:  utf8.RuneCountInString(before[nl+1:]) + 1,
		Message: message(e),
	}
}

func message(e *formula.Error) string {
	s := e.Detail
	if s == "" {
		s = strings.ReplaceAll(string(e.Code), "-", " ")
	}
	if e.Command != "" && !strings.Contains(s, e.Command) {
		s += ": " + e.Command
	}
	return s
}

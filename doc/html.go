package doc

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"html"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"

	"github.com/tamnd/learn3/ref"
)

// Math turns TeX into MathML. The result goes into the page as it is, so it must be safe.
type Math interface {
	MathML(tex string, display bool) (string, error)
}

// MathError is an error of a Math with its place in the formula.
type MathError struct {
	Line, Column int // from 1, in characters
	Message      string
}

func (e *MathError) Error() string { return e.Message }

// Renderer makes HTML from texts. The zero value shows formulas as TeX.
type Renderer struct {
	Math Math
	// Picture gives the address of an uploaded picture. Without it the address is "/blob/" and the id.
	Picture func(id string) string
}

// Render makes HTML that can be stored. It has marks where Fill puts titles and links. The problems are formulas that Math cannot read, and those show their source.
func (r *Renderer) Render(d *Doc) (string, []Problem) {
	w := &writer{r: r, d: d, headings: d.Headings()}
	w.children(d.root)
	return w.b.String(), d.problems(w.at)
}

type writer struct {
	r        *Renderer
	d        *Doc
	b        strings.Builder
	at       []problemAt
	headings []Heading
	formulas int
	inLink   bool
}

func (w *writer) raw(s ...string) {
	for _, s := range s {
		w.b.WriteString(s)
	}
}

func (w *writer) text(s string) { w.b.WriteString(html.EscapeString(s)) }

func (w *writer) children(n ast.Node) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		w.node(c)
	}
}

func (w *writer) in(open, end string, n ast.Node) {
	w.raw(open)
	w.children(n)
	w.raw(end)
}

func (w *writer) node(n ast.Node) {
	src := w.d.source
	switch n := n.(type) {
	case *ast.Text:
		if n.IsRaw() {
			w.text(string(n.Segment.Value(src)))
		} else {
			w.text(string(unescape(n.Segment.Value(src))))
		}
		if n.HardLineBreak() || n.SoftLineBreak() && w.d.profile.Breaks {
			w.raw("<br>\n")
		} else if n.SoftLineBreak() {
			w.raw("\n")
		}
	case *ast.String:
		w.text(string(n.Value))
	case *ast.Paragraph:
		if w.d.profile.Line {
			w.children(n)
			return
		}
		w.in("<p>", "</p>\n", n)
	case *ast.TextBlock:
		w.children(n)
		if n.NextSibling() != nil {
			w.raw("\n")
		}
	case *ast.Heading:
		h := w.headings[0]
		w.headings = w.headings[1:]
		// The page has a title of level 1 already.
		tag := "h" + itoa(min(h.Level+1, 6))
		w.raw("<", tag, ` id="`, html.EscapeString(h.ID), `">`)
		w.children(n)
		w.raw("</", tag, ">\n")
	case *ast.ThematicBreak:
		w.raw("<hr>\n")
	case *ast.Blockquote:
		w.in("<blockquote>\n", "</blockquote>\n", n)
	case *ast.List:
		tag := "ul"
		if n.IsOrdered() {
			tag = "ol"
		}
		w.raw("<", tag)
		if n.IsOrdered() && n.Start != 1 {
			w.raw(` start="`, itoa(n.Start), `"`)
		}
		w.in(">\n", "</"+tag+">\n", n)
	case *ast.ListItem:
		w.in("<li>", "</li>\n", n)
	case *ast.CodeBlock:
		var code strings.Builder
		writeLines(&code, n, src)
		w.code("", code.String())
	case *ast.FencedCodeBlock:
		var code strings.Builder
		writeLines(&code, n, src)
		w.code(string(n.Language(src)), code.String())
	case *ast.CodeSpan:
		w.raw("<code>")
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				w.text(string(bytes.ReplaceAll(t.Segment.Value(src), []byte("\n"), []byte(" "))))
			}
		}
		w.raw("</code>")
	case *ast.Emphasis:
		if n.Level == 2 {
			w.in("<strong>", "</strong>", n)
		} else {
			w.in("<em>", "</em>", n)
		}
	case *extast.Strikethrough:
		w.in("<del>", "</del>", n)
	case *ast.Link:
		w.link(target(n, src), n, func() { w.children(n) })
	case *ast.AutoLink:
		w.link(target(n, src), n, func() { w.text(string(n.Label(src))) })
	case *ast.Image:
		w.picture(n)
	case *extast.Table:
		w.in("<div class=\"table\"><table>\n", "</tbody></table></div>\n", n)
	case *extast.TableHeader:
		w.raw("<thead><tr>")
		w.cells(n, "th")
		w.raw("</tr></thead><tbody>\n")
	case *extast.TableRow:
		w.raw("<tr>")
		w.cells(n, "td")
		w.raw("</tr>\n")
	case *mathNode:
		w.math(n.tex, n.display && !w.d.profile.Line, n.pos)
	case *mathBlock:
		w.raw(`<div class="display">`)
		w.math(n.tex(src), true, n.pos)
		w.text(n.tail)
		w.raw("</div>\n")
	case *refNode:
		w.ref(n)
	case *div:
		w.div(n)
	case *ast.LinkReferenceDefinition:
	default:
		// A new kind of node shows its text and no HTML.
		w.text(w.d.textOf(n))
	}
}

func (w *writer) cells(row ast.Node, tag string) {
	for c := row.FirstChild(); c != nil; c = c.NextSibling() {
		w.raw("<", tag)
		if c, ok := c.(*extast.TableCell); ok && c.Alignment != extast.AlignNone {
			w.raw(` class="`, c.Alignment.String(), `"`)
		}
		w.in(">", "</"+tag+">", c)
	}
}

// target returns the address of a link, or nothing for another node.
func target(n ast.Node, src []byte) string {
	switch n := n.(type) {
	case *ast.Link:
		return string(util.URLEscape(n.Destination, true))
	case *ast.AutoLink:
		u := string(util.URLEscape(n.URL(src), false))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(u), "mailto:") {
			u = "mailto:" + u
		}
		return u
	}
	return ""
}

// safeLink says whether an address can be the target of a link.
func safeLink(u string) bool {
	low := strings.ToLower(u)
	for _, s := range []string{"https://", "http://", "mailto:", "#"} {
		if strings.HasPrefix(low, s) && len(low) > len(s) {
			return true
		}
	}
	return false
}

func (w *writer) link(u string, n ast.Node, content func()) {
	if w.inLink || !safeLink(u) {
		if !w.inLink {
			w.at = append(w.at, problemAt{w.pos(n), "A link starts with https://, http:// or mailto:."})
		}
		content()
		return
	}
	w.raw(`<a href="`, html.EscapeString(u), `"`)
	if u[0] != '#' {
		w.raw(` rel="nofollow ugc noopener"`)
	}
	w.raw(">")
	w.inLink = true
	content()
	w.inLink = false
	w.raw("</a>")
}

// pos finds a place in the source near a node.
func (w *writer) pos(n ast.Node) int {
	for m := n; m != nil; m = m.FirstChild() {
		if t, ok := m.(*ast.Text); ok {
			return t.Segment.Start
		}
	}
	for m := n; m != nil; m = m.Parent() {
		if m.Type() == ast.TypeBlock && m.Lines() != nil && m.Lines().Len() > 0 {
			return m.Lines().At(0).Start
		}
	}
	return 0
}

// pictureID reads "blob:id", the address of an uploaded picture.
func pictureID(dest []byte) (string, bool) {
	id, ok := strings.CutPrefix(string(dest), "blob:")
	if !ok || id == "" || len(id) > 100 {
		return "", false
	}
	for _, c := range []byte(id) {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return "", false
		}
	}
	return id, true
}

func (w *writer) picture(n *ast.Image) {
	alt := strings.TrimSpace(w.d.textOf(n))
	id, ok := pictureID(n.Destination)
	if !ok {
		w.at = append(w.at, problemAt{w.pos(n), "Upload the picture. A picture from another site is shown as a link."})
		w.link(string(util.URLEscape(n.Destination, true)), n, func() { w.text(cmp.Or(alt, string(n.Destination))) })
		return
	}
	if alt == "" {
		w.at = append(w.at, problemAt{w.pos(n), "Say what the picture shows, for those who cannot see it."})
	}
	u := "/blob/" + id
	if w.r.Picture != nil {
		u = w.r.Picture(id)
	}
	w.raw(`<img src="`, html.EscapeString(u), `" alt="`, html.EscapeString(alt), `" loading="lazy">`)
}

func (w *writer) math(tex string, display bool, pos int) {
	w.formulas++
	limit := w.d.profile.Formulas
	var msg string
	switch {
	case limit > 0 && w.formulas > limit:
		if w.formulas == limit+1 {
			w.at = append(w.at, problemAt{pos, "The text has more than " + itoa(limit) + " formulas. The rest are shown as source."})
		}
	case tooLong(tex):
		msg = "The formula has more than " + itoa(MaxFormula) + " characters."
		w.at = append(w.at, problemAt{pos, msg})
	case w.r.Math != nil:
		out, err := w.r.Math.MathML(tex, display)
		if err == nil {
			w.raw(out)
			return
		}
		msg = err.Error()
		if e, ok := errors.AsType[*MathError](err); ok {
			pos = offset(w.d.source, pos, e.Line, e.Column)
		}
		w.at = append(w.at, problemAt{pos, msg})
	}
	w.raw(`<code class="tex"`)
	if msg != "" {
		w.raw(` title="`, html.EscapeString(msg), `"`)
	}
	w.raw(">")
	w.text(strings.TrimSpace(tex))
	w.raw("</code>")
}

// offset goes to a line and a column, counted from a place in the source.
func offset(src []byte, pos, line, column int) int {
	for ; line > 1; line-- {
		i := bytes.IndexByte(src[pos:], '\n')
		if i < 0 {
			return pos
		}
		pos += i + 1
	}
	for i := range string(src[pos:]) {
		if column <= 1 || src[pos+i] == '\n' {
			return pos + i
		}
		column--
	}
	return pos
}

// The marks have names that no other HTML has. All text is escaped, so a person cannot write one.
const (
	refOpen     = `<x-ref k="`
	refEnd      = "</x-ref>"
	spoilerOpen = `<x-spoiler k="`
	spoilerEnd  = "</x-spoiler>"
	wordOpen    = `<x-word k="`
)

func (w *writer) ref(n *refNode) {
	if w.inLink {
		w.text(n.words())
		return
	}
	w.raw(refOpen, html.EscapeString(n.ref.String()), `" w="`, html.EscapeString(n.words()), `">`)
	w.text(n.text)
	w.raw(refEnd)
}

func (w *writer) div(n *div) {
	switch {
	case !n.allowed:
		w.children(n)
	case n.kind == "spoiler":
		w.raw(spoilerOpen, html.EscapeString(n.ref.String()), `">`, "\n")
		w.children(n)
		w.raw(spoilerEnd, "\n")
	default:
		w.raw(`<div class="block `, n.kind, `"><p class="kind">`, wordOpen, n.kind, `">`)
		if n.title != "" {
			w.raw(` <span class="title">`)
			w.text(n.title)
			w.raw("</span>")
		}
		w.raw("</p>\n")
		w.children(n)
		w.raw("</div>\n")
	}
}

func (w *writer) code(lang, code string) {
	w.raw("<pre><code")
	if lang = Slug(lang); lang != "" {
		w.raw(` class="language-`, html.EscapeString(lang), `"`)
	}
	w.raw(">")
	if lang == "lean" || lang == "lean4" {
		w.lean(code)
	} else {
		w.text(code)
	}
	w.raw("</code></pre>\n")
}

func itoa(n int) string { return strconv.Itoa(n) }

// Marks returns the references that a stored text needs, each one once. A page collects them from all its texts and asks for the cards once.
func Marks(stored string) []ref.Ref { return marked(stored, refOpen, spoilerOpen) }

func marked(stored string, kinds ...string) []ref.Ref {
	var out []ref.Ref
	seen := map[ref.Ref]bool{}
	for {
		i := strings.Index(stored, `<x-`)
		if i < 0 {
			return out
		}
		stored = stored[i:]
		for _, open := range kinds {
			rest, ok := strings.CutPrefix(stored, open)
			if !ok {
				continue
			}
			key, _, _ := strings.Cut(rest, `"`)
			if r, err := ref.Parse(html.UnescapeString(key)); err == nil && !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
		stored = stored[3:]
	}
}

// Shown returns the references of a stored text that a reader sees at once, in the order of the text. The ones in a spoiler are not there, but its exercise is.
func Shown(stored string) []ref.Ref {
	var b strings.Builder
	for depth := 0; ; {
		open, end := strings.Index(stored, spoilerOpen), strings.Index(stored, spoilerEnd)
		at := end
		if open >= 0 && open < end {
			at = open
		}
		if at < 0 {
			if depth == 0 {
				b.WriteString(stored)
			}
			return Marks(b.String())
		}
		if depth == 0 {
			b.WriteString(stored[:at])
		}
		if at == end {
			stored, depth = stored[end+len(spoilerEnd):], max(depth-1, 0)
			continue
		}
		head, rest, _ := strings.Cut(stored[at:], ">")
		if depth == 0 {
			b.WriteString(head + ">")
		}
		stored, depth = rest, depth+1
	}
}

// View is what one viewer gets.
type View struct {
	// Cards has the references that the viewer may see.
	Cards map[ref.Ref]ref.Card
	// Open says whether the viewer has finished an exercise, and then its spoilers are open.
	Open func(ref.Ref) bool
	// Opened is Open for a program that must look for the answer. Finish asks it once for all spoilers of its texts that name an exercise.
	Opened func(ctx context.Context, exercises []ref.Ref) (map[ref.Ref]bool, error)
	// Word gives the word for the kind of a block, as "theorem", and for "hidden" and "solution", in the language of the page. Without it the words are English.
	Word func(kind string) string
}

func (v View) word(kind string) string {
	if v.Word != nil {
		return v.Word(kind)
	}
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

// Fill puts titles and links into stored HTML for one viewer. The result is safe HTML. A reference without a card shows the words in the source.
func Fill(stored string, v View) string {
	var b strings.Builder
	for {
		i := strings.Index(stored, "<")
		if i < 0 {
			break
		}
		b.WriteString(stored[:i])
		stored = stored[i:]
		if !strings.HasPrefix(stored, "<x-") && !strings.HasPrefix(stored, "</x-") {
			b.WriteByte('<')
			stored = stored[1:]
			continue
		}
		if rest, ok := strings.CutPrefix(stored, refOpen); ok {
			key, rest, _ := strings.Cut(rest, `" w="`)
			written, rest, _ := strings.Cut(rest, `">`)
			words, rest, _ := strings.Cut(rest, refEnd)
			v.link(&b, key, written, words)
			stored = rest
		} else if rest, ok := strings.CutPrefix(stored, spoilerOpen); ok {
			key, rest, _ := strings.Cut(rest, `">`)
			v.spoiler(&b, key)
			stored = rest
		} else if rest, ok := strings.CutPrefix(stored, spoilerEnd); ok {
			b.WriteString("</div></details>")
			stored = rest
		} else if rest, ok := strings.CutPrefix(stored, wordOpen); ok {
			kind, rest, _ := strings.Cut(rest, `">`)
			b.WriteString(html.EscapeString(v.word(kind)))
			stored = rest
		} else {
			b.WriteString("&lt;")
			stored = stored[1:]
		}
	}
	b.WriteString(stored)
	return b.String()
}

// Finish fills stored texts in place. It asks look once for the references of all of them. A nil look gives no cards, and Finish uses the other fields of v as they are.
func Finish(ctx context.Context, look ref.Lookup, v View, texts ...*string) error {
	var refs []ref.Ref
	for _, t := range texts {
		refs = append(refs, Marks(*t)...)
	}
	if look != nil && len(refs) > 0 {
		cards, err := look(ctx, refs)
		if err != nil {
			return err
		}
		v.Cards = cards
	}
	if v.Opened != nil {
		var exercises []ref.Ref
		for _, t := range texts {
			exercises = append(exercises, marked(*t, spoilerOpen)...)
		}
		if len(exercises) > 0 {
			open, err := v.Opened(ctx, exercises)
			if err != nil {
				return err
			}
			v.Open = func(r ref.Ref) bool { return open[r] }
		}
	}
	for _, t := range texts {
		*t = Fill(*t, v)
	}
	return nil
}

// link writes a reference. The strings written and words are HTML already.
func (v View) link(b *strings.Builder, key, written, words string) {
	r, err := ref.Parse(html.UnescapeString(key))
	c, ok := v.Cards[r]
	if err != nil || !ok || c.URL == "" {
		b.WriteString(`<span class="ref none">` + written + `</span>`)
		return
	}
	switch {
	case words != "":
	case r.Kind == ref.Tag:
		words = written // the capital letters of the writer make a long tag easier to read
	default:
		words = html.EscapeString(c.Title)
	}
	// [[rank]] can go to a note, and the card says so.
	kind := cmp.Or(c.Ref.Kind, r.Kind)
	b.WriteString(`<a class="ref ` + html.EscapeString(string(kind)) + `" href="` + html.EscapeString(c.URL) + `"`)
	if hint := c.Subtitle; hint != "" {
		b.WriteString(` title="` + html.EscapeString(hint) + `"`)
	}
	b.WriteString(`>` + words + `</a>`)
}

func (v View) spoiler(b *strings.Builder, key string) {
	r, err := ref.Parse(html.UnescapeString(key))
	open, words := "", v.word("hidden")
	if err == nil {
		if v.Open != nil && v.Open(r) {
			open = " open"
		}
		words = v.word("solution")
		if c, ok := v.Cards[r]; ok {
			words += ": " + c.Title
		}
	}
	b.WriteString(`<details class="spoiler"` + open + `><summary>` + html.EscapeString(words) + `</summary><div>`)
}

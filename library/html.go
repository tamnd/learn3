package library

import (
	"html"
	"slices"
	"strings"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// renderer is the version of the HTML that render makes. A new number makes all texts again when somebody installs a pack.
const renderer = "2"

// Mark is the place in a text where a page can put something about an item, as a link to its own page. Marks finds it.
const (
	markOpen  = "<l3-item>"
	markClose = "</l3-item>"
)

// Marks calls a function for each item in a text and puts the result in the place of the mark. The text has the items in the order of the book.
func Marks(text string, fn func(label string) string) string {
	var b strings.Builder
	b.Grow(len(text))
	for {
		start, rest, ok := strings.Cut(text, markOpen)
		b.WriteString(start)
		if !ok {
			return b.String()
		}
		label, after, _ := strings.Cut(rest, markClose)
		b.WriteString(fn(html.UnescapeString(label)))
		text = after
	}
}

// Block returns one item of a text, as a theorem or an exercise, with its element. It returns nothing when the text does not have the item. The text comes from Section, so each element in it has an end.
func Block(text, label string) string {
	at := strings.Index(text, ` id="`+html.EscapeString(label)+`"`)
	if at < 0 {
		return ""
	}
	return element(text[strings.LastIndexByte(text[:at], '<'):])
}

// element returns the first element of a text, which starts with its tag. It returns nothing when the element has no end.
func element(text string) string {
	tag := text[1:]
	if n := strings.IndexAny(tag, " >"); n >= 0 {
		tag = tag[:n]
	}
	for depth, end := 0, 0; ; {
		next := strings.IndexByte(text[end:], '<')
		if next < 0 {
			return ""
		}
		end += next + 1
		name, closes := strings.CutPrefix(text[end:], "/")
		if after, ok := strings.CutPrefix(name, tag); !ok || after == "" || after[0] != ' ' && after[0] != '>' {
			continue
		}
		if !closes {
			depth++
			continue
		}
		if depth--; depth == 0 {
			return text[:end+len(tag)+len("/>")]
		}
	}
}

// Prompts calls a function for each prompt at the end of a page with exercises, and puts the result behind the words of the prompt. The function gets the number of the prompt, from 1, and its HTML.
//
// A book ends such a page with a heading and some things to talk about. So this is the part behind the last heading, when it has no exercise in it. Each entry of a list is a prompt, and so is each paragraph below the list. A part without a list has a prompt in each paragraph.
func Prompts(text string, fn func(n int, prompt string) string) string {
	at := strings.LastIndex(text, "<h2")
	if at < 0 || strings.Contains(text[at:], ` data-kind="`) {
		return text
	}
	start := at + len(element(text[at:]))
	lists := strings.Contains(text[start:], "<ul") || strings.Contains(text[start:], "<ol")
	var b strings.Builder
	b.WriteString(text[:start])
	n, listed := 0, false
	add := func(prompt, end string) {
		n++
		b.WriteString(prompt)
		b.WriteString(fn(n, prompt))
		b.WriteString(end)
	}
	// each cuts a text into its elements. What is between them stays.
	each := func(text string, fn func(e string)) {
		for {
			i := strings.IndexByte(text, '<')
			e := ""
			if i >= 0 {
				e = element(text[i:])
			}
			if e == "" {
				b.WriteString(text)
				return
			}
			b.WriteString(text[:i])
			fn(e)
			text = text[i+len(e):]
		}
	}
	each(text[start:], func(e string) {
		switch {
		case strings.HasPrefix(e, "<ul"), strings.HasPrefix(e, "<ol"):
			listed = true
			open, end := strings.IndexByte(e, '>')+1, strings.LastIndexByte(e, '<')
			b.WriteString(e[:open])
			each(e[open:end], func(li string) {
				open := strings.IndexByte(li, '>') + 1
				b.WriteString(li[:open])
				add(li[open:len(li)-len("</li>")], "</li>")
			})
			b.WriteString(e[end:])
		case strings.HasPrefix(e, "<p>") && (listed || !lists):
			add(e, "")
		default:
			b.WriteString(e)
		}
	})
	return b.String()
}

// maxPrompt is the number of letters of a prompt in a list.
const maxPrompt = 120

// PromptAt returns the prompt with the number n of a page, and its first words without marks. Both are empty when the page has no such prompt.
func PromptAt(text string, n int) (prompt, words string) {
	Prompts(text, func(i int, p string) string {
		if i == n {
			prompt = p
		}
		return ""
	})
	words = strings.Join(strings.Fields(plain(prompt)), " ")
	if r := []rune(words); len(r) > maxPrompt {
		words = string(r[:maxPrompt])
		if i := strings.LastIndexByte(words, ' '); i > 0 {
			words = words[:i]
		}
		words += "…"
	}
	return prompt, words
}

// Definition returns the part of a text that defines a term, and the label of its item when it has one. A book prints a term in bold letters where it defines it, so this is the definition or the paragraph with the first of the names in bold letters. A paragraph comes with the formulas that belong to it.
func Definition(text string, names ...string) (part, label string) {
	at := bold(text, names)
	if at < 0 {
		return "", ""
	}
	for start := 0; start <= at; {
		next := strings.IndexByte(text[start:], '<')
		start += next
		e := element(text[start:])
		if start+len(e) <= at {
			start += max(len(e), 1)
			continue
		}
		end := start + len(e)
		if !strings.HasPrefix(e, "<p>") && !strings.HasPrefix(e, "<p ") {
			if id, ok := strings.CutPrefix(e[:strings.IndexByte(e, '>')], `<div class="block"`); ok {
				_, id, _ = strings.Cut(id, ` id="`)
				id, _, _ = strings.Cut(id, `"`)
				label = html.UnescapeString(id)
			}
			return e, label
		}
		for {
			rest := strings.TrimLeft(text[end:], "\n")
			if !strings.HasPrefix(rest, `<span class="display"`) && !strings.HasPrefix(rest, `<p class="cont"`) {
				return text[start:end], ""
			}
			end = len(text) - len(rest) + len(element(rest))
		}
	}
	return "", ""
}

// bold returns the place of the first name that a text has in bold letters, or -1.
func bold(text string, names []string) int {
	const open, end = "<strong>", "</strong>"
	for at := 0; ; {
		next := strings.Index(text[at:], open)
		if next < 0 {
			return -1
		}
		at += next
		words, _, _ := strings.Cut(text[at+len(open):], end)
		words = strings.Join(strings.Fields(plain(words)), " ")
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, words) }) {
			return at
		}
		at += len(open)
	}
}

// render makes the HTML of a page from the text of a pack. Everything that it writes comes from a token of pack.Scan, so a tag or an attribute that the format does not allow cannot get through. A formula with an error shows its TeX.
//
// A link to an item, a section or a concept goes to /ref/, which knows the current name. So the HTML of a text stays correct when the next edition changes a name in another place.
func render(math doc.Math, subject, src string) string {
	ids := map[string]bool{}
	pack.Scan(src, func(t pack.Token) {
		if id, ok := t.Get("id"); ok {
			ids[id] = true
		}
	})
	w := &writer{math: math, subject: subject, ids: ids}
	pack.Scan(src, w.token)
	return w.b.String()
}

type writer struct {
	b       strings.Builder
	math    doc.Math
	subject string
	ids     map[string]bool // the places in this text
	marks   []string        // the items that have no mark yet, and an empty string for a block that is no item
	spans   []bool          // whether each open span is the head of a block
}

func (w *writer) raw(s ...string) {
	for _, s := range s {
		w.b.WriteString(s)
	}
}

// open writes the start of a tag. The values can have any text.
func (w *writer) open(tag string, attrs ...string) {
	w.raw("<", tag)
	for a := range slices.Chunk(attrs, 2) {
		if a[1] != "" {
			w.raw(" ", a[0], `="`, html.EscapeString(a[1]), `"`)
		}
	}
	w.raw(">")
}

func (w *writer) mark(label string) {
	if label != "" {
		w.raw(markOpen, html.EscapeString(label), markClose)
	}
}

func (w *writer) token(t pack.Token) {
	get := func(name string) string {
		v, _ := t.Get(name)
		return v
	}
	id := get("id")
	switch {
	case t.Type == pack.Chars:
		w.raw(html.EscapeString(t.Text))
	case t.Type == pack.Formula:
		_, display := t.Get("display")
		w.formula(t.Text, display, id, get("data-number"))
	case t.Type == pack.End:
		w.end(t.Tag)
	case t.Tag == "div" && get("data-kind") != "", t.Tag == "figure":
		label := ""
		if _, ok := doc.Label(id, w.subject); ok {
			label = id
		}
		w.marks = append(w.marks, label)
		w.open(t.Tag, "class", "block", "data-kind", get("data-kind"), "id", id)
	case t.Tag == "div":
		w.marks = append(w.marks, "")
		w.open("div", "class", get("class"), "data-depth", get("data-depth"), "data-number", get("data-number"), "id", id)
	case t.Tag == "table":
		w.raw(`<div class="table">`)
		w.open("table", "id", id)
	case t.Tag == "span":
		w.spans = append(w.spans, get("class") == "head")
		w.open("span", "class", get("class"), "id", id)
	case t.Tag == "a":
		w.link(get("href"), id)
	case t.Tag == "img":
		// The name of a figure is its hash, so the address needs no edition.
		w.open("img", "src", "/"+w.subject+"/"+get("src"), "alt", get("alt"), "width", get("width"), "height", get("height"), "loading", "lazy")
	default:
		var attrs []string
		for _, a := range t.Attr {
			attrs = append(attrs, a.Name, a.Value)
		}
		w.open(t.Tag, attrs...)
	}
}

func (w *writer) end(tag string) {
	switch tag {
	case "table":
		w.raw("</table></div>")
		return
	case "div", "figure":
		// An item with no head has its mark at the end.
		n := len(w.marks) - 1
		w.mark(w.marks[n])
		w.marks = w.marks[:n]
	}
	w.raw("</", tag, ">")
	if tag == "span" {
		n := len(w.spans) - 1
		if w.spans[n] && len(w.marks) > 0 {
			last := &w.marks[len(w.marks)-1]
			w.mark(*last)
			*last = ""
		}
		w.spans = w.spans[:n]
	}
}

func (w *writer) formula(tex string, display bool, id, number string) {
	out := formula(w.math, tex, display)
	if !display {
		w.raw(out)
		return
	}
	// A formula can be in a paragraph, so this is a span.
	w.open("span", "class", "display", "id", id)
	w.raw(out)
	if number != "" {
		w.raw(`<span class="number">(`, html.EscapeString(number), ")</span>")
	}
	if _, ok := doc.Label(id, w.subject); ok {
		w.mark(id)
	}
	w.raw("</span>")
}

// formula makes MathML, or shows the TeX of a formula with an error.
func formula(math doc.Math, tex string, display bool) string {
	if math != nil {
		if m, err := math.MathML(tex, display); err == nil {
			return m
		}
	}
	return `<code class="tex">` + html.EscapeString(strings.TrimSpace(tex)) + "</code>"
}

func (w *writer) link(href, id string) {
	kind, to, _ := pack.Link(href)
	class, rel := "", ""
	switch kind {
	case pack.ToSite:
		rel = "noopener"
	case pack.ToPlace:
	case pack.ToSection:
		href = "/" + w.subject + "/" + to
	case pack.ToConcept:
		class, href = "concept", "/ref/"+ref.Ref{Kind: ref.Concept, Key: w.subject + "/" + to}.String()
	case pack.ToLabel:
		if w.ids[to] {
			href = "#" + to
		} else if r := labelRef(to, w.subject); !r.IsZero() {
			href = "/ref/" + r.String()
		}
	}
	w.open("a", "class", class, "href", href, "rel", rel, "id", id)
}

// labelRef returns the reference of a label.
func labelRef(label, subject string) ref.Ref {
	r, _ := doc.Label(label, subject)
	return r
}

package library

import (
	"context"
	"html"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// textSections is the number of sections in one answer of Texts.
const textSections = 20

// Texts returns the texts of an edition for a search, in the order of the books. Each theorem, exercise and other thing with a name of its own is one text, and what is left of a section is another one. All languages are there. The texts have no hints and no solutions. A text without a title of its own has an empty one.
//
// A call reads some sections, from the one with the number from. The second result is the number for the next call, and it is zero at the end.
func (s *Service) Texts(ctx context.Context, e *Edition, from int) (list []access.Text, next int, err error) {
	end := min(from+textSections, len(e.order))
	for _, path := range e.order[min(from, end):end] {
		items, err := s.Items(ctx, e, path)
		if err != nil {
			return nil, 0, err
		}
		titles := map[string]pack.Text{}
		for _, i := range items {
			titles[i.Label] = i.Title
		}
		for _, lang := range e.Info.Languages {
			text, in, err := s.Section(ctx, e, path, lang)
			if err != nil {
				return nil, 0, err
			}
			if in != lang {
				continue // there is no translation
			}
			add := func(r ref.Ref, title pack.Text, body string) {
				list = append(list, access.Text{Ref: r, Audience: access.Everybody, Lang: lang, Title: mixedTitle(e.Text(title, lang)), Body: body})
			}
			rest, parts := split(text, e.Info.Subject)
			// "Notes" and "Works cited" are in each chapter, and they have no number. Their titles say nothing about the text.
			title := e.sections[path].Section.Title
			if e.sections[path].Section.Number == "" {
				title = nil
			}
			add(ref.Ref{Kind: ref.Section, Key: e.Info.Subject + "/" + path}, title, rest)
			for _, p := range parts {
				add(labelRef(p.label, e.Info.Subject), titles[p.label], p.text)
			}
		}
	}
	if end < len(e.order) {
		next = end
	}
	return list, next, nil
}

// mixedTitle makes a text for a search from a title of a pack.
func mixedTitle(title string) string {
	var m doc.Mixed
	parts := strings.Split(title, "$")
	for i, part := range parts {
		switch {
		case i%2 == 0:
			m.Text(part)
		case i == len(parts)-1:
			m.Text("$" + part)
		default:
			m.Formula(part)
		}
	}
	return m.String()
}

// labelled is the text of one item.
type labelled struct {
	label string
	text  string
}

// ends has the elements that end a line of the text.
var ends = []string{"p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "li", "ul", "ol", "pre", "figure", "figcaption", "tr", "table", "blockquote", "br", "hr"}

// split takes the items out of the HTML of a section, and makes texts with formulas from them and from the rest. The number and the title of an item are not in its text.
func split(text, subject string) (rest string, items []labelled) {
	var all, one doc.Mixed
	now := &all
	label, depth := "", 0 // the item around this place, and the number of open div elements in it
	for text != "" {
		i := strings.IndexByte(text, '<')
		if i < 0 {
			i = len(text)
		}
		now.Text(strings.ReplaceAll(html.UnescapeString(text[:i]), "\n", " "))
		text = text[i:]
		end := strings.IndexByte(text, '>')
		if end < 0 {
			break
		}
		tag := text[1:end]
		name, _, _ := strings.Cut(strings.TrimPrefix(tag, "/"), " ")
		switch {
		case name == "math" || strings.HasPrefix(tag, `code class="tex"`) || strings.HasPrefix(text, markOpen) || tag == `span class="head"` && label != "" && one.String() == "":
			e := element(text)
			if e == "" {
				break
			}
			switch name {
			case "math":
				_, tex, _ := strings.Cut(e, "<annotation")
				_, tex, _ = strings.Cut(tex, ">")
				tex, _, _ = strings.Cut(tex, "</annotation>")
				now.Formula(html.UnescapeString(tex))
			case "code":
				now.Formula(html.UnescapeString(e[end+1 : len(e)-len("</code>")]))
			}
			text = text[len(e):]
			continue
		case tag == "/div" && label != "":
			if depth--; depth == 0 {
				items = append(items, labelled{label, one.String()})
				label, one, now = "", doc.Mixed{}, &all
			}
		case name == "div" && tag[0] != '/' && label != "":
			depth++
		case strings.HasPrefix(tag, `div class="block"`):
			_, id, _ := strings.Cut(tag, ` id="`)
			id, _, _ = strings.Cut(id, `"`)
			if id = html.UnescapeString(id); id != "" && !labelRef(id, subject).IsZero() {
				label, depth, now = id, 1, &one
			}
		}
		if name == "td" || name == "th" {
			now.Text(" ")
		} else if slices.Contains(ends, name) {
			now.Text("\n")
		}
		text = text[end+1:]
	}
	return all.String(), items
}

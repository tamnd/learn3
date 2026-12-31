package library

import (
	"context"
	"html"
	"regexp"
	"slices"
	"strings"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// Face is a thing in a book as a question and its answer, for a card. Both are HTML.
type Face struct {
	Ref   ref.Ref // with the current name
	Title string
	Place string // where it is, as "Theorem 1.2 · Lines in the plane"
	URL   string // of its place in the text
	Front string
	Back  string
	Lang  string // of the back
}

// Faces makes questions from things in the current editions. A concept asks for its definition, a theorem with a name asks what it says, and a check has a question already. All other things are absent, and so is a thing that is gone.
func (s *Service) Faces(ctx context.Context, lang string, refs ...ref.Ref) (map[ref.Ref]Face, error) {
	found, err := s.Find(ctx, refs, lang)
	if err != nil {
		return nil, err
	}
	m := faces{s: s, ctx: ctx, lang: lang, texts: map[string][2]string{}}
	out := make(map[ref.Ref]Face, len(found))
	for _, r := range refs {
		f, ok := found[r]
		if !ok || f.Gone != "" {
			continue
		}
		if m.e, err = s.Current(ctx, f.Ref.Subject()); err != nil {
			return nil, err
		}
		x := Face{Ref: f.Ref, Title: f.Title, Place: f.Subtitle, URL: f.URL}
		switch f.Ref.Kind {
		case ref.Concept:
			err = m.concept(&x, f.Name)
		case ref.Statement, ref.Exercise:
			err = m.item(&x, f.Name)
		}
		if err != nil {
			return nil, err
		}
		if x.Back != "" {
			out[r] = x
		}
	}
	return out, nil
}

type faces struct {
	s     *Service
	ctx   context.Context
	e     *Edition
	lang  string
	texts map[string][2]string // the sections, each with its language
}

// section reads a section once. It returns an empty text when there is none.
func (m *faces) section(path string) (text, in string, err error) {
	key := m.e.Info.Subject + "/" + path
	if t, ok := m.texts[key]; ok {
		return t[0], t[1], nil
	}
	text, in, err = m.s.Section(m.ctx, m.e, path, m.lang)
	if errs.KindOf(err) == errs.NotFound {
		text, in, err = "", "", nil
	}
	m.texts[key] = [2]string{text, in}
	return text, in, err
}

func (m *faces) concept(x *Face, id string) error {
	c := m.e.Concept(id)
	if c == nil || c.Home == "" {
		return nil
	}
	text, in, err := m.section(c.Home)
	if err != nil {
		return err
	}
	part, _ := Definition(text, c.Names()...)
	x.Front, x.Back, x.Lang = title(x.Title), m.alone(part, c.Home), in
	return nil
}

func (m *faces) item(x *Face, label string) error {
	i, err := m.s.Item(m.ctx, m.e, label)
	if err != nil {
		return err
	}
	kind, asks := question(i)
	if !asks {
		return nil
	}
	text, in, err := m.section(i.Section)
	if err != nil {
		return err
	}
	block := m.alone(Block(text, label), i.Section)
	if kind == "" {
		x.Front, x.Back, x.Lang = title(x.Title), block, in
		return nil
	}
	answer, in, err := m.s.Answer(m.ctx, m.e, label, kind, m.lang)
	if err != nil {
		return err
	}
	x.Front, x.Back, x.Lang = block, m.alone(answer, i.Section), in
	return nil
}

func title(s string) string { return "<p><strong>" + html.EscapeString(s) + "</strong></p>" }

// question says if an item can be a card. For a check, the kind is the one of its answer.
func question(i Item) (kind string, ok bool) {
	prefix, _, _ := strings.Cut(i.Label, ":")
	switch prefix {
	case "thm", "prop", "lem", "cor", "law":
		return "", len(i.Title) > 0
	case "chk":
		for _, kind := range []string{pack.Answer, pack.Solution} {
			if slices.Contains(i.Answers, kind) {
				return kind, true
			}
		}
	}
	return "", false
}

var placeNames = regexp.MustCompile(` id="[^"]*"`)

// alone makes a part of a section ready for another page. Its links go to the section, and it has no names of places, because the page can have the same part twice.
func (m *faces) alone(part, section string) string {
	part = placeNames.ReplaceAllString(part, "")
	part = strings.ReplaceAll(part, `href="#`, `href="/`+m.e.Info.Subject+"/"+section+"#")
	return Marks(part, func(string) string { return "" })
}

// Questions returns the things in a section that Faces can make a card from: first the checks, then what the section defines, then the theorems with a name.
func (s *Service) Questions(ctx context.Context, e *Edition, path string) ([]ref.Ref, error) {
	items, err := s.Items(ctx, e, path)
	if err != nil {
		return nil, err
	}
	var out, named []ref.Ref
	for _, i := range items {
		kind, ok := question(i)
		r, known := doc.Label(i.Label, e.Info.Subject)
		switch {
		case !ok || !known:
		case kind != "":
			out = append(out, r)
		default:
			named = append(named, r)
		}
	}
	for _, id := range e.Defines(path) {
		out = append(out, ref.Ref{Kind: ref.Concept, Key: e.Info.Subject + "/" + id})
	}
	return append(out, named...), nil
}

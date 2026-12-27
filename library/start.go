package library

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// longStart is the number of characters of a start, and manyStarts is how many of them the service keeps in memory.
const (
	longStart  = 280
	manyStarts = 4096
)

// Starts returns the first words of theorems, exercises and other items, and of the definitions of concepts, for a card. The result is HTML with formulas and without links or blocks, so it can be in a link. A thing with no words, as a figure, a volume or an old name with nothing new, is absent.
func (s *Service) Starts(ctx context.Context, refs []ref.Ref, lang string) (map[ref.Ref]string, error) {
	found, err := s.Find(ctx, refs, lang)
	if err != nil {
		return nil, err
	}
	out := map[ref.Ref]string{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		clear(out)
		texts := map[string]string{} // by the subject, the language and the path of the section
		for r, f := range found {
			if f.Gone != "" || f.Kind != LabelName && f.Kind != ConceptName {
				continue
			}
			e, err := s.now(tx, r.Subject())
			if err != nil {
				return err
			}
			key := e.ID.String() + " " + lang + " " + string(f.Kind) + " " + f.Name
			start, known := s.start(key)
			if !known {
				if start, err = s.readStart(tx, e, f, lang, texts); err != nil {
					return err
				}
				s.keep(key, start)
			}
			if start != "" {
				out[r] = start
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) start(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start, ok := s.starts[key]
	return start, ok
}

// keep puts a start in the memory. An edition does not change, so a start is correct as long as somebody asks for it.
func (s *Service) keep(key, start string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.starts) >= manyStarts {
		clear(s.starts)
	}
	s.starts[key] = start
}

// readStart takes a start from the text of the section.
func (s *Service) readStart(tx *db.Tx, e *Edition, f Found, lang string, texts map[string]string) (string, error) {
	var section string
	var names []string
	if f.Kind == ConceptName {
		c := e.Concept(f.Name)
		section, names = c.Home, c.Names()
	} else {
		load := finder{s: s, tx: tx, e: e, items: map[string]*pack.Item{}}
		if err := load.load([]name{{LabelName, f.Name}}); err != nil {
			return "", err
		}
		if i := load.items[f.Name]; i != nil {
			section = i.Section
		}
	}
	if section == "" {
		return "", nil // the label of a section, or a concept that the book does not define yet
	}
	for _, in := range slices.Compact([]string{lang, e.source()}) {
		key := e.Info.Subject + " " + in + " " + section
		text, known := texts[key]
		if !known {
			b, err := file(tx, e.ID, pack.SectionFile(in, section))
			if err != nil && errs.KindOf(err) != errs.NotFound {
				return "", err
			}
			text = string(b)
			texts[key] = text
		}
		if text == "" {
			continue
		}
		var part string
		if names != nil {
			part, _ = Definition(text, names...)
		} else {
			part = Block(text, f.Name)
		}
		start := Start(part, longStart)
		if start != "" && in != lang {
			start = `<span lang="` + in + `">` + start + "</span>"
		}
		return start, nil
	}
	return "", nil
}

// Start returns the first words of a part of a text, up to a number of characters. It keeps the formulas, the bold and italic letters and the code. It leaves out the head of the part, the links and the numbers of formulas, and it ends before the first figure, table or program. The part comes from Block or Definition, so each element in it has an end.
func Start(part string, most int) string {
	var b strings.Builder
	var open []string // the elements that need an end
	size, space := 0, false
	word := func() { // comes before a word or a formula
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
	}
	for more := true; more && part != ""; {
		text, rest, tagged := strings.Cut(part, "<")
		if words := strings.Fields(text); len(words) > 0 {
			space = space || strings.ContainsAny(text[:1], " \n\t")
			for i, w := range words {
				if size += utf8.RuneCountInString(w) + 1; size > most {
					b.WriteString("…")
					more = false
					break
				}
				space = space || i > 0
				word()
				b.WriteString(w)
			}
			space = strings.ContainsAny(text[len(text)-1:], " \n\t")
		} else if text != "" {
			space = true
		}
		if !tagged || !more {
			break
		}
		part = part[len(text):]
		tag, _, _ := strings.Cut(rest, ">")
		name, _, _ := strings.Cut(tag, " ")
		switch name {
		case "math":
			e := element(part)
			if size += utf8.RuneCountInString(plain(e)); size > most && b.Len() > 0 {
				b.WriteString(" …")
				more = false
				break
			}
			word()
			b.WriteString(strings.Replace(e, ` display="block"`, "", 1))
			part = part[len(e):]
			continue
		case "figure", "img", "table", "pre":
			more = false
		case "span", strings.Trim(markOpen, "<>"):
			if name != "span" || strings.Contains(tag, `class="head"`) || strings.Contains(tag, `class="number"`) || strings.Contains(tag, `class="qed"`) {
				part = part[len(element(part)):]
				continue
			}
			space = space || strings.Contains(tag, `class="display"`)
		case "em", "strong", "code", "sub", "sup":
			word()
			b.WriteString("<" + name + ">")
			open = append(open, name)
		case "/em", "/strong", "/code", "/sub", "/sup":
			b.WriteString("<" + name + ">")
			open = open[:len(open)-1]
		case "a", "/a", "/span":
		default:
			space = true // a block starts or ends here
		}
		part = part[len("<")+len(tag)+len(">"):]
	}
	for _, name := range slices.Backward(open) {
		b.WriteString("</" + name + ">")
	}
	return b.String()
}

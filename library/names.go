package library

import (
	"cmp"
	"encoding/json/v2"
	"slices"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/library/pack"
)

// NameKind says what a name belongs to.
type NameKind string

// The kinds of names. A label is the name of an item or a section, as "thm:rank-nullity". The name of a section is its path.
const (
	VolumeName  NameKind = "volume"
	SectionName NameKind = "section"
	ConceptName NameKind = "concept"
	LabelName   NameKind = "label"
)

type name struct {
	kind NameKind
	name string
}

// names has the title of each name of an edition.
type names map[name]pack.Text

// add puts in the names of everything but the items.
func (n names) add(volumes []pack.Volume, concepts []pack.Concept) {
	for _, v := range volumes {
		n[name{VolumeName, v.Code}] = v.Title
		for _, c := range v.Chapters {
			for _, s := range c.Sections {
				n[name{SectionName, s.Path}] = s.Title
				if s.Label != "" {
					n[name{LabelName, s.Label}] = s.Title
				}
			}
		}
	}
	for _, c := range concepts {
		n[name{ConceptName, c.ID}] = c.Term
	}
}

func namesOfPack(p *pack.Pack) names {
	n := names{}
	n.add(p.Volumes, p.Concepts)
	for i := range p.Items {
		n[name{LabelName, p.Items[i].Label}] = itemTitle(&p.Info, &p.Items[i])
	}
	return n
}

func namesOfEdition(tx *db.Tx, e *Edition) (names, error) {
	n := names{}
	concepts := make([]pack.Concept, 0, len(e.concepts))
	for _, c := range e.concepts {
		concepts = append(concepts, *c)
	}
	n.add(e.Volumes, concepts)
	for data, err := range tx.Rows[string]("SELECT data FROM library_item WHERE edition = ?", e.ID) {
		var i pack.Item
		if err == nil {
			err = json.Unmarshal([]byte(data), &i)
		}
		if err != nil {
			return nil, err
		}
		n[name{LabelName, i.Label}] = itemTitle(&e.Info, &i)
	}
	return n, nil
}

// common has the names of the two kinds that a pack does not have to name.
var common = map[string]pack.Text{
	pack.Equation: {"en": "Equation", "vi": "Phương trình"},
	pack.Figure:   {"en": "Figure", "vi": "Hình"},
}

// kindName returns the name of a kind of item, as "Theorem".
func kindName(info *pack.Info, kind, lang string) string {
	return cmp.Or(info.Kinds[kind].Name.In(lang, info.Languages[0]), common[kind].In(lang, "en"), kind)
}

// called returns the kind and the number of an item, as "Theorem 2.3".
func called(info *pack.Info, i *pack.Item, lang string) string {
	s := kindName(info, i.Kind, lang)
	if i.Number != "" {
		s += " " + i.Number
	}
	return s
}

// itemTitle returns the title of an item, or its kind and number when it has none.
func itemTitle(info *pack.Info, i *pack.Item) pack.Text {
	if len(i.Title) > 0 {
		return i.Title
	}
	t := pack.Text{}
	for _, lang := range info.Languages {
		t[lang] = called(info, i, lang)
	}
	return t
}

// moves has the new name for old names.
type moves map[name]string

func movesOf(m pack.Moved) moves {
	out := moves{}
	for kind, list := range map[NameKind]map[string]string{LabelName: m.Labels, SectionName: m.Sections, ConceptName: m.Concepts} {
		for from, to := range list {
			out[name{kind, from}] = to
		}
	}
	return out
}

// longest is how many times a name can change. It stops a circle.
const longest = 20

// follow finds the name that something has now. The second result is false when it is gone.
func (m moves) follow(n name, there func(name) bool) (name, bool) {
	for range longest {
		if there(n) {
			return n, true
		}
		to, ok := m[n]
		if !ok {
			return n, false
		}
		n.name = to
	}
	return n, false
}

// Change says what another edition does to the names in the edition that people read.
type Change struct {
	Subject string
	From    string // the edition that people read, or empty for the first one
	To      string
	New     int       // the number of new names
	Moved   []NewName // the names that lead to another name now
	Gone    []OldName // the names that lead to nothing. Posts that name them keep the title
}

// OldName is a name that is no longer in the content.
type OldName struct {
	Kind  NameKind
	Name  string
	Title string
}

// NewName is an old name with the new one.
type NewName struct {
	OldName
	To string
}

func compare(from, to names, m moves, source string) Change {
	var c Change
	there := func(n name) bool { _, ok := to[n]; return ok }
	for n, title := range from {
		old := OldName{n.kind, n.name, title.In("en", source)}
		switch now, ok := m.follow(n, there); {
		case !ok:
			c.Gone = append(c.Gone, old)
		case now != n:
			c.Moved = append(c.Moved, NewName{old, now.name})
		}
	}
	for n := range to {
		if _, ok := from[n]; !ok {
			c.New++
		}
	}
	order := func(a, b OldName) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name)) }
	slices.SortFunc(c.Gone, order)
	slices.SortFunc(c.Moved, func(a, b NewName) int { return order(a.OldName, b.OldName) })
	return c
}

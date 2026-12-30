package library

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/ref"
)

// Found is where a reference leads now.
type Found struct {
	ref.Card
	Name string // the current name, as "thm:rank-nullity" or "A1/02-systems"
	Kind NameKind

	// Section is the path of the section that has it. A volume has none, and a concept that no book defines has the section that uses it first.
	Section string

	// Gone is the last edition that had it, or empty when it is still there.
	Gone string
}

// Kinds returns the kinds of references to content.
func (s *Service) Kinds() []ref.Kind {
	return []ref.Kind{ref.Volume, ref.Section, ref.Concept, ref.Statement, ref.Exercise}
}

// Resolve returns the cards of references. Everybody can read the content.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	found, err := s.Find(ctx, refs, v.Lang)
	if err != nil {
		return nil, err
	}
	out := make(map[ref.Ref]ref.Card, len(found))
	for r, f := range found {
		out[r] = f.Card
	}
	return out, nil
}

// Find looks for references in the current editions. An old name leads to the new one, and a name that is gone has the title that it had. A reference to nothing is absent. The Ref in the result has the current name.
func (s *Service) Find(ctx context.Context, refs []ref.Ref, lang string) (out map[ref.Ref]Found, err error) {
	bySubject := map[string][]ref.Ref{}
	for _, r := range refs {
		if slices.Contains(s.Kinds(), r.Kind) && r.Subject() != "" {
			bySubject[r.Subject()] = append(bySubject[r.Subject()], r)
		}
	}
	if len(bySubject) == 0 {
		return nil, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		out = map[ref.Ref]Found{}
		for subject, list := range bySubject {
			e, err := s.now(tx, subject)
			if errs.KindOf(err) == errs.NotFound {
				continue
			}
			if err != nil {
				return err
			}
			f := finder{s: s, tx: tx, e: e, lang: lang, items: map[string]*pack.Item{}}
			if err := f.find(list, out); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

type finder struct {
	s     *Service
	tx    *db.Tx
	e     *Edition
	lang  string
	items map[string]*pack.Item // nil for a label that is not in the edition
}

// nameOf reads the name in a reference.
func nameOf(r ref.Ref) name {
	_, key, _ := strings.Cut(r.Key, "/")
	switch r.Kind {
	case ref.Volume:
		return name{VolumeName, key}
	case ref.Concept:
		return name{ConceptName, key}
	case ref.Section:
		if !strings.Contains(key, ":") {
			return name{SectionName, key}
		}
	}
	return name{LabelName, key}
}

// refOf makes the reference of a name.
func refOf(n name, subject string) ref.Ref {
	r := ref.Ref{Key: subject + "/" + n.name}
	switch n.kind {
	case VolumeName:
		r.Kind = ref.Volume
	case ConceptName:
		r.Kind = ref.Concept
	case SectionName:
		r.Kind = ref.Section
	case LabelName:
		return labelRef(n.name, subject)
	}
	return r
}

// Names returns a reference and the ones with the old names of the same thing. So a page can find the texts from the time before a new name. An old name that has a new thing in the current edition is not there. For a concept, its terms in all languages are names too.
func (s *Service) Names(ctx context.Context, r ref.Ref) ([]ref.Ref, error) {
	all, err := s.Olds(ctx, r)
	delete(all, r)
	return append([]ref.Ref{r}, slices.SortedFunc(maps.Keys(all), func(a, b ref.Ref) int { return strings.Compare(a.Key, b.Key) })...), err
}

// Olds is Names for many references. Each name leads to the reference from the call that it belongs to.
func (s *Service) Olds(ctx context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
	out, bySubject := map[ref.Ref]ref.Ref{}, map[string]map[name]ref.Ref{}
	for _, r := range refs {
		out[r] = r
		subject := r.Subject()
		if subject == "" {
			continue
		}
		if bySubject[subject] == nil {
			bySubject[subject] = map[name]ref.Ref{}
		}
		bySubject[subject][nameOf(r)] = r
	}
	if len(bySubject) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for subject, last := range bySubject {
			e, err := s.now(tx, subject)
			if errs.KindOf(err) == errs.NotFound {
				continue
			}
			if err != nil {
				return err
			}
			f := finder{s: s, tx: tx, e: e, items: map[string]*pack.Item{}}
			if err := f.words(last, out); err != nil {
				return err
			}
			for range longest {
				if last, err = f.olds(last, out); err != nil {
					return err
				}
				if len(last) == 0 {
					break
				}
			}
		}
		return nil
	})
}

// words adds the terms of the concepts. A word that was the name of another concept before still means that one.
func (f *finder) words(names map[name]ref.Ref, out map[ref.Ref]ref.Ref) error {
	means, all := map[string]ref.Ref{}, []string{}
	for n, r := range names {
		if c := f.e.Concept(n.name); n.kind == ConceptName && c != nil {
			for _, w := range f.e.words(c) {
				means[w], all = r, append(all, w)
			}
		}
	}
	if len(all) == 0 {
		return nil
	}
	before, err := f.tx.All[string]("SELECT name FROM library_moved WHERE subject = ? AND kind = ? AND name {{in texts}}", f.e.Info.Subject, string(ConceptName), db.List(all))
	if err != nil {
		return err
	}
	for w, r := range means {
		x := refOf(name{ConceptName, w}, f.e.Info.Subject)
		if _, known := out[x]; !known && !slices.Contains(before, w) {
			out[x] = r
		}
	}
	return nil
}

// olds goes one step back: from names to the names that they had before.
func (f *finder) olds(last map[name]ref.Ref, out map[ref.Ref]ref.Ref) (map[name]ref.Ref, error) {
	byKind, before := map[NameKind][]string{}, map[name]ref.Ref{}
	for n := range last {
		byKind[n.kind] = append(byKind[n.kind], n.name)
	}
	type moved struct{ Name, NewName string }
	for kind, names := range byKind {
		rows, err := f.tx.All[moved]("SELECT name, new_name FROM library_moved WHERE subject = ? AND kind = ? AND new_name {{in texts}}", f.e.Info.Subject, string(kind), db.List(names))
		if err != nil {
			return nil, err
		}
		olds := make([]name, len(rows))
		for i, r := range rows {
			olds[i] = name{kind, r.Name}
		}
		if err := f.load(olds); err != nil {
			return nil, err
		}
		for i, n := range olds {
			old := refOf(n, f.e.Info.Subject)
			_, there := f.card(n)
			_, known := out[old]
			if !there && !known && !old.IsZero() {
				out[old] = last[name{kind, rows[i].NewName}]
				before[n] = out[old]
			}
		}
	}
	return before, nil
}

func (f *finder) find(refs []ref.Ref, out map[ref.Ref]Found) error {
	names := make([]name, len(refs))
	for i, r := range refs {
		names[i] = nameOf(r)
	}
	if err := f.load(names); err != nil {
		return err
	}
	for i, n := range names {
		found, ok, err := f.one(n)
		if err != nil {
			return err
		}
		if ok {
			out[refs[i]] = found
		}
	}
	return nil
}

// load gets items from the database in one query.
func (f *finder) load(names []name) error {
	var labels []string
	for _, n := range names {
		if _, known := f.items[n.name]; n.kind == LabelName && !known {
			labels = append(labels, n.name)
			f.items[n.name] = nil
		}
	}
	if len(labels) == 0 {
		return nil
	}
	for data, err := range f.tx.Rows[string]("SELECT data FROM library_item WHERE edition = ? AND label {{in texts}}", f.e.ID, db.List(labels)) {
		i := &pack.Item{}
		if err == nil {
			err = json.Unmarshal([]byte(data), i)
		}
		if err != nil {
			return err
		}
		f.items[i.Label] = i
	}
	return nil
}

func (f *finder) one(n name) (Found, bool, error) {
	first := n
	for range longest {
		if err := f.load([]name{n}); err != nil {
			return Found{}, false, err
		}
		if found, ok := f.card(n); ok {
			return found, true, nil
		}
		to, err := f.tx.One[string]("SELECT new_name FROM library_moved WHERE subject = ? AND kind = ? AND name = ?", f.e.Info.Subject, string(n.kind), n.name)
		if errs.KindOf(err) == errs.NotFound {
			break
		}
		if err != nil {
			return Found{}, false, err
		}
		n.name = to
	}
	if n.kind == ConceptName {
		if id := f.e.term(n.name); id != "" {
			found, ok := f.card(name{ConceptName, id})
			return found, ok, nil
		}
	}
	return f.gone(first, n)
}

// gone looks for the title that something had. The old name is there when nobody read an edition with the new one.
func (f *finder) gone(tries ...name) (Found, bool, error) {
	for _, n := range tries {
		type row struct{ Title, Edition string }
		r, err := f.tx.One[row]("SELECT title, edition FROM library_gone WHERE subject = ? AND kind = ? AND name = ?", f.e.Info.Subject, string(n.kind), n.name)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		var title pack.Text
		if err == nil {
			err = json.Unmarshal([]byte(r.Title), &title)
		}
		if err != nil {
			return Found{}, false, err
		}
		found := f.found(n, title, "", "")
		found.URL = "/ref/" + found.Ref.String()
		found.Gone = r.Edition
		return found, true, nil
	}
	return Found{}, false, nil
}

func (f *finder) found(n name, title pack.Text, subtitle, path string) Found {
	subject := f.e.Info.Subject
	return Found{Name: n.name, Kind: n.kind, Card: ref.Card{Ref: refOf(n, subject), Title: f.s.Plain(f.e.Text(title, f.lang)), Subtitle: f.s.Plain(subtitle), URL: "/" + subject + "/" + path}}
}

// card returns the card of a name in the edition.
func (f *finder) card(n name) (Found, bool) {
	switch n.kind {
	case VolumeName:
		if v := f.e.Volume(n.name); v != nil {
			return f.found(n, v.Title, v.Code, v.Code), true
		}
	case ConceptName:
		if c := f.e.Concept(n.name); c != nil {
			volume := ""
			if home, ok := f.e.Section(c.Home); ok {
				volume = f.e.Text(home.Volume.Title, f.lang)
			}
			out := f.found(n, c.Term, volume, "concepts/"+url.PathEscape(c.ID))
			out.Section = cmp.Or(c.Home, c.FirstMet)
			return out, true
		}
	case SectionName, LabelName:
		// A path is not a label, and a label is not a path.
		if p, ok := f.e.Section(n.name); ok && (n.kind == LabelName) == (n.name == p.Section.Label) {
			number := p.Section.Number
			if c := p.Chapter; number == "" && c != nil {
				// Each chapter has a page "Exercises", so the card says which chapter it is.
				if number = c.Number; p.Section.Kind != "opening" {
					number = strings.TrimSpace(number + " " + f.e.Text(c.Title, f.lang))
				}
			}
			out := f.found(n, p.Section.Title, join(number, f.e.Text(p.Volume.Title, f.lang)), p.Section.Path)
			out.Section = p.Section.Path
			return out, true
		}
		if i := f.items[n.name]; n.kind == LabelName && i != nil {
			p, _ := f.e.Section(i.Section)
			volume := ""
			if p.Volume != nil {
				volume = f.e.Text(p.Volume.Title, f.lang)
			}
			first := ""
			if len(i.Title) > 0 {
				first = called(&f.e.Info, i, f.lang)
			}
			out := f.found(n, itemTitle(&f.e.Info, i), join(first, volume), i.Section+"#"+i.Label)
			out.Section = i.Section
			return out, true
		}
	}
	return Found{}, false
}

// join puts a point between two parts of a line, and nothing when one of them is empty.
func join(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + " · " + b
}

package note

import (
	"context"
	"net/url"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// name returns the name of a note in [[name]]. The same words can name a concept of the subject. A link with another subject, as [[physics/force]], is never a note.
func (s *Service) name(r ref.Ref) (string, bool) {
	if r.Kind != ref.Concept {
		return "", false
	}
	key := r.Key
	if s.opt.Subject != "" {
		var ok bool
		if key, ok = strings.CutPrefix(key, s.opt.Subject+"/"); !ok {
			return "", false
		}
	}
	return key, key != "" && !strings.Contains(key, "/")
}

// link stores the names in a text.
func (s *Service) link(tx *db.Tx, n row, d *doc.Doc) error {
	if _, err := tx.Exec("DELETE FROM note_link WHERE note = ?", n.ID); err != nil {
		return err
	}
	for _, r := range d.Refs() {
		name, ok := s.name(r)
		if !ok {
			continue
		}
		if _, err := tx.Exec("INSERT INTO note_link (author, name, note) VALUES (?, ?, ?)", n.Author, name, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// Named returns the note with a name or an old name.
func (s *Service) Named(ctx context.Context, v access.Viewer, name string) (Note, error) {
	if !v.SignedIn() {
		return Note{}, errGone
	}
	var note id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		note, err = tx.One[id.ID]("SELECT m.note FROM note_name m JOIN note_note t ON t.id = m.note WHERE m.author = ? AND m.name = ? AND t.deleted = 0", v.User, doc.Slug(name))
		return err
	})
	if errs.KindOf(err) == errs.NotFound {
		return Note{}, errGone
	}
	if err != nil {
		return Note{}, err
	}
	return s.Get(ctx, v, note)
}

// Back returns the notes with a link to a note, the one that was saved last first.
func (s *Service) Back(ctx context.Context, v access.Viewer, note, before id.ID) (List, error) {
	if _, err := s.one(ctx, v, note); err != nil {
		return List{}, err
	}
	return s.list(ctx, v, before, "t.deleted = 0 AND t.id <> ? AND t.id IN (SELECT l.note FROM note_link l JOIN note_name m ON m.author = l.author AND m.name = l.name WHERE m.note = ?)", note, note)
}

// Finish puts the titles and the addresses into the HTML of notes, and fills their places. [[rank]] goes to the note of the viewer with that name, else to the concept. When there is none of them, it goes to the page that makes the note, with the class "new".
func (s *Service) Finish(ctx context.Context, v access.Viewer, view doc.View, notes ...*Note) error {
	var texts []*string
	for _, n := range notes {
		texts = append(texts, &n.HTML)
	}
	if err := s.places(ctx, v, notes); err != nil {
		return err
	}
	return s.finish(ctx, v, view, texts...)
}

func (s *Service) finish(ctx context.Context, v access.Viewer, view doc.View, texts ...*string) error {
	return doc.Finish(ctx, func(ctx context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) { return s.cards(ctx, v, refs) }, view, texts...)
}

// Preview returns the HTML of a text that is not stored yet.
func (s *Service) Preview(ctx context.Context, v access.Viewer, view doc.View, text string) (string, error) {
	w, err := s.read(text)
	if err != nil {
		return "", err
	}
	return w.html, s.finish(ctx, v, view, &w.html)
}

func (s *Service) cards(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	cards := map[ref.Ref]ref.Card{}
	if s.opt.Cards != nil {
		found, err := s.opt.Cards(access.With(ctx, v), refs)
		if err != nil {
			return nil, err
		}
		cards = found
	}
	names := map[string]ref.Ref{}
	var list []string
	for _, r := range refs {
		if name, ok := s.name(r); ok {
			names[name] = r
			list = append(list, name)
		}
	}
	if len(list) == 0 || !v.SignedIn() {
		return cards, nil
	}
	type named struct {
		Name  string
		ID    id.ID
		Title string
	}
	var mine []named
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		mine, err = tx.All[named]("SELECT m.name, t.id, t.title FROM note_name m JOIN note_note t ON t.id = m.note WHERE m.author = ? AND m.name {{in texts}} AND t.deleted = 0", v.User, db.List(list))
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, n := range mine {
		cards[names[n.Name]] = card(n.ID, n.Title)
	}
	for name, r := range names {
		if _, ok := cards[r]; !ok {
			t := ref.Capital(strings.ReplaceAll(name, "-", " "))
			cards[r] = ref.Card{Ref: ref.Ref{Kind: "new", Key: name}, Title: t, URL: "/notes/new?title=" + url.QueryEscape(t)}
		}
	}
	return cards, nil
}

func card(note id.ID, title string) ref.Card {
	return ref.Card{Ref: ref.Of(ref.Note, note), Title: title, URL: "/notes/" + note.String()}
}

// Kinds returns the kind of a note, and the kind of a link to one.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Note, SharedKind} }

// Resolve makes cards for the notes of the viewer, and for the links that the viewer has.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out := map[ref.Ref]ref.Card{}
	var list []id.ID
	for _, r := range refs {
		if r.Kind == SharedKind {
			n, _, err := s.open(ctx, r.Key)
			if err == nil {
				out[r] = ref.Card{Ref: r, Title: n.Title, URL: "/n/" + r.Key, Author: n.Author}
			} else if errs.KindOf(err) != errs.NotFound {
				return nil, err
			}
		} else if i, ok := r.ID(); ok {
			list = append(list, i)
		}
	}
	if len(list) == 0 || !v.SignedIn() {
		return out, nil
	}
	type named struct {
		ID    id.ID
		Title string
	}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for n, err := range tx.Rows[named]("SELECT id, title FROM note_note WHERE author = ? AND id {{in ids}} AND deleted = 0", v.User, db.List(list)) {
			if err != nil {
				return err
			}
			c := card(n.ID, n.Title)
			c.Author = v.User
			out[c.Ref] = c
		}
		return nil
	})
	return out, err
}

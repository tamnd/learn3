package shelf

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// URL returns the address of the page of an entry.
func URL(entry id.ID) string { return "/shelved/" + entry.String() }

// Kinds returns the kind of an entry.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Entry} }

// Resolve makes cards for the entries on the shelves that the viewer can read. The author of the card is the person who put the thing there, and for a note this is its author.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	var ids []id.ID
	for _, r := range refs {
		if x, ok := r.ID(); ok {
			ids = append(ids, x)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	list, shelves, err := s.find(ctx, v, ids)
	out := make(map[ref.Ref]ref.Card, len(list))
	for _, e := range list {
		x := ref.Of(ref.Entry, e.ID)
		out[x] = ref.Card{Ref: x, Title: e.Title, Subtitle: shelves[e.Shelf].Group.Title, URL: e.URL, Author: e.By.ID}
	}
	return out, err
}

// Thing returns the note or the article of an entry. It has no filter for a viewer.
func (s *Service) Thing(ctx context.Context, entry ref.Ref) (ref.Ref, error) {
	x, ok := entry.ID()
	if !ok || entry.Kind != ref.Entry {
		return ref.Ref{}, errGone
	}
	list, err := s.rows(ctx, "id = ?", x)
	if err != nil {
		return ref.Ref{}, err
	}
	if len(list) == 0 {
		return ref.Ref{}, errGone
	}
	return list[0].Thing, nil
}

// Has says whether a thing is on some shelf.
func (s *Service) Has(ctx context.Context, thing ref.Ref) (yes bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		yes, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM shelf_entry WHERE thing = ?)", thing)
		return err
	})
	return yes, err
}

// Withdraw takes a thing off all shelves.
func (s *Service) Withdraw(tx *db.Tx, thing ref.Ref) error {
	_, err := tx.Exec("DELETE FROM shelf_entry WHERE thing = ?", thing)
	return err
}

// Shift hears that another audience can read a channel. The shelf asks for the rights each time, so only a deleted channel changes something: its audience is zero, and its things go away.
func (s *Service) Shift(tx *db.Tx, shelf id.ID, to access.Audience) error {
	if to != (access.Audience{}) {
		return nil
	}
	_, err := tx.Exec("DELETE FROM shelf_entry WHERE shelf = ?", shelf)
	return err
}

// Subscribe takes the deleted things off the shelves, and the notes of a person who left a group off its shelves. Nobody there then sees what the person writes later.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("shelf.gone", []string{"note.deleted", "article.deleted"}, func(ctx context.Context, e event.Event) error {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Withdraw(tx, e.Object) })
	})
	b.On("shelf.left", []string{"group.left"}, func(ctx context.Context, e event.Event) error {
		group, ok := e.Object.ID()
		if !ok {
			return nil
		}
		// The person can be back when this runs.
		if in, err := s.opt.Member(ctx, e.Author, group); err != nil || in {
			return err
		}
		return s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM shelf_entry WHERE grp = ? AND person = ? AND thing LIKE 'note:%'", group, e.Author)
			return err
		})
	})
}

// Export writes what a person put on shelves. The notes and the articles are in their own folders.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	list, err := s.rows(ctx, "person = ? ORDER BY id", person)
	if err != nil {
		return err
	}
	type entry struct {
		Channel id.ID   `json:"channel"`
		Thing   ref.Ref `json:"thing"`
		At      string  `json:"at"`
	}
	out := make([]entry, len(list))
	for i, r := range list {
		out[i] = entry{r.Shelf, r.Thing, r.ID.Time().UTC().Format("2006-01-02T15:04:05Z")}
	}
	return f.JSON("shelves.json", out)
}

// Erase takes everything that a person put on shelves away.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM shelf_entry WHERE person = ?", person)
	return err
}

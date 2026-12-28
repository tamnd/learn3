package notify

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
)

// Item is one line of the list. It can join more than one thing, as three answers to one question.
type Item struct {
	ID     id.ID           `json:"id"` // of the newest thing in the line
	What   What            `json:"what"`
	More   string          `json:"more,omitzero"`
	People []access.Person `json:"people"`          // who did it, the last one first, and at most three
	Others int             `json:"others,omitzero"` // how many more people did it
	Count  int             `json:"count"`           // how many things are in the line
	About  ref.Card        `json:"about,omitzero"`
	Object ref.Card        `json:"object,omitzero"` // the newest thing
	At     time.Time       `json:"at"`
	New    bool            `json:"new"` // the person did not see it yet
}

// Page is a part of the list.
type Page struct {
	Items []Item `json:"items"`
	Next  id.ID  `json:"next,omitzero"` // for the next page, or zero at the end
	Until id.ID  `json:"until"`         // the newest line. Send it to Seen
}

type row struct {
	ID     id.ID
	What   What
	About  ref.Ref
	Object ref.Ref
	Actor  id.ID
	More   string
	At     time.Time
	Seen   bool
}

const columns = "SELECT id, what, about, object, actor, more, at, seen FROM notify_item "

// List returns the lines of the viewer, the newest first. Before is zero for the first page.
func (s *Service) List(ctx context.Context, v access.Viewer, before id.ID) (p Page, err error) {
	if !v.SignedIn() {
		return p, errSignIn
	}
	if before <= 0 {
		before = math.MaxInt64
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err = tx.All[row](columns+"WHERE person = ? AND shown = 1 AND id < ? ORDER BY id DESC LIMIT ?", v.User, before, pageRows+1)
		return err
	})
	if err != nil {
		return p, err
	}
	if len(rows) > pageRows {
		rows = rows[:pageRows]
		p.Next = rows[pageRows-1].ID
	}
	if len(rows) > 0 {
		p.Until = rows[0].ID
	}
	p.Items, err = s.lines(ctx, v, rows)
	return p, err
}

// lines joins rows that belong together, and leaves out what the viewer cannot see any more.
func (s *Service) lines(ctx context.Context, v access.Viewer, rows []row) ([]Item, error) {
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r row) bool { return r.Actor != 0 && slices.Contains(hidden, r.Actor) })
	var refs []ref.Ref
	var actors []id.ID
	for _, r := range rows {
		for _, x := range []ref.Ref{r.About, r.Object} {
			if !x.IsZero() {
				refs = append(refs, x)
			}
		}
		if r.Actor != 0 {
			actors = append(actors, r.Actor)
		}
	}
	slices.SortFunc(refs, func(a, b ref.Ref) int { return strings.Compare(a.String(), b.String()) })
	slices.Sort(actors)
	cards, err := s.opt.Cards(access.With(ctx, v), slices.Compact(refs))
	if err != nil {
		return nil, err
	}
	people, err := s.opt.People.People(ctx, slices.Compact(actors))
	if err != nil {
		return nil, err
	}
	type key struct {
		what  What
		about ref.Ref
		more  string
		day   string
		seen  bool
	}
	at := map[key]int{}
	who := map[key][]id.ID{}
	items := []Item{}
	for _, r := range rows {
		about, ok := cards[r.About]
		object, there := cards[r.Object]
		if !ok && !r.About.IsZero() || !there && !r.Object.IsZero() {
			continue
		}
		if p, ok := people[r.Actor]; r.Actor != 0 && (!ok || p.Gone) {
			continue
		}
		k := key{what: r.What, about: r.About, more: r.More, seen: r.Seen}
		switch {
		case r.What.daily():
			k.day = r.At.Format(time.DateOnly)
		case r.About.IsZero():
			k.about = r.Object
		}
		i, ok := at[k]
		if !ok {
			i = len(items)
			at[k] = i
			items = append(items, Item{ID: r.ID, What: r.What, More: r.More, People: []access.Person{}, About: about, Object: object, At: r.At, New: !r.Seen})
		}
		items[i].Count++
		if r.Actor == 0 || r.What == Tagged || slices.Contains(who[k], r.Actor) {
			continue
		}
		who[k] = append(who[k], r.Actor)
		if len(who[k]) > mostNames {
			items[i].Others++
			continue
		}
		items[i].People = append(items[i].People, people[r.Actor])
	}
	for i, x := range items {
		// "and 1 other person" is longer than the name.
		if x.Others == 0 && len(x.People) == mostNames || len(x.People) < mostNames {
			continue
		}
		items[i].People, items[i].Others = x.People[:mostNames-1], x.Others+1
	}
	return items, nil
}

// Count returns how many new things the viewer has.
func (s *Service) Count(ctx context.Context, v access.Viewer) (n int, err error) {
	if !v.SignedIn() {
		return 0, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		n, err = tx.One[int]("SELECT COUNT(*) FROM notify_item WHERE person = ? AND seen = 0 AND shown = 1", v.User)
		return err
	})
	return n, err
}

// Seen says that the viewer saw all lines up to one of them. Such a line is in no letter.
func (s *Service) Seen(ctx context.Context, v access.Viewer, until id.ID) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.change(ctx, v.User, "UPDATE notify_item SET seen = 1, mail = 0 WHERE person = ? AND id <= ? AND seen = 0 AND shown = 1", v.User, until)
}

// Passed says that a person read the parts of some things, each one up to a part with an id. The lines about these parts are not new any more, and neither are the lines about a whole thing. A feature with a chat calls it in the transaction that keeps what the person read.
func (s *Service) Passed(tx *db.Tx, person id.ID, upto map[ref.Ref]id.ID) error {
	var about []string
	for r := range upto {
		about = append(about, r.String())
	}
	var saw []id.ID
	for r, err := range tx.Rows[row](columns+"WHERE person = ? AND seen = 0 AND about {{in texts}}", person, db.List(about)) {
		if err != nil {
			return err
		}
		if x, ok := r.Object.ID(); !ok || x <= upto[r.About] {
			saw = append(saw, r.ID)
		}
	}
	if len(saw) == 0 {
		return nil
	}
	if _, err := tx.Exec("UPDATE notify_item SET seen = 1, mail = 0 WHERE id {{in ids}}", db.List(saw)); err != nil {
		return err
	}
	return live.Send(tx, live.Signal{Person: person, Kind: Signal})
}

// Visit says that the viewer opened some things themselves. The lines about them are not new any more. It returns the number of the new things that are left. The keys are the ids of the things, as they are in an address, and an unknown one does nothing.
func (s *Service) Visit(ctx context.Context, v access.Viewer, keys ...string) (n int, err error) {
	if n, err = s.Count(ctx, v); err != nil || n == 0 {
		return n, err
	}
	var rows []row
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err = tx.All[row](columns+"WHERE person = ? AND seen = 0 AND shown = 1", v.User)
		return err
	})
	if err != nil {
		return n, err
	}
	var saw []id.ID
	for _, r := range rows {
		for _, x := range []ref.Ref{r.About, r.Object} {
			if _, ok := x.ID(); ok && slices.Contains(keys, x.Key) {
				saw = append(saw, r.ID)
				break
			}
		}
	}
	if len(saw) == 0 {
		return n, nil
	}
	return n - len(saw), s.change(ctx, v.User, "UPDATE notify_item SET seen = 1, mail = 0 WHERE person = ? AND id {{in ids}}", v.User, db.List(saw))
}

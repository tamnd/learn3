package list

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Subscribe ends what two people have in their lists when one of them blocks the other. A person who left a list stays marked, so an end of the block does not let the owner add them again.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("list.blocked", []string{"account.blocked"}, func(ctx context.Context, e event.Event) error {
		other, ok := e.Object.ID()
		if !ok {
			return nil
		}
		return s.db.Write(ctx, func(tx *db.Tx) error {
			for _, pair := range [][2]id.ID{{e.Actor, other}, {other, e.Actor}} {
				for _, q := range []string{
					"DELETE FROM list_member WHERE person = ? AND gone = 0 AND list IN (SELECT id FROM list_list WHERE author = ?)",
					"DELETE FROM list_follow WHERE person = ? AND list IN (SELECT id FROM list_list WHERE author = ?)",
				} {
					if _, err := tx.Exec(q, pair[0], pair[1]); err != nil {
						return err
					}
				}
			}
			return nil
		})
	})
}

// Kinds returns the kind of a list.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.List} }

// Resolve makes cards for the lists that the viewer can see.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	var ids []id.ID
	for _, r := range refs {
		if i, ok := r.ID(); ok {
			ids = append(ids, i)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	all, err := s.lists(ctx, v, "l.id {{in ids}}", db.List(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[ref.Ref]ref.Card, len(all))
	for _, l := range all {
		r := ref.Of(ref.List, l.ID)
		out[r] = ref.Card{Ref: r, Title: l.Name, Subtitle: "@" + l.Owner.Handle, URL: "/lists/" + l.ID.String(), Author: l.Owner.ID}
	}
	return out, nil
}

// Export writes the lists of a person with the people on them, and the lists that the person follows. It does not have the lists of others that the person is on, because their owners made them.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	v := access.Viewer{User: person}
	type mine struct {
		List
		Handles []string `json:"handles"`
	}
	lists := []mine{}
	all, err := s.Of(ctx, v, person)
	if err != nil {
		return err
	}
	for _, l := range all {
		var ids []id.ID
		if err := s.db.Read(ctx, func(tx *db.Tx) error {
			ids, err = members(tx, l.ID)
			return err
		}); err != nil {
			return err
		}
		people, err := s.opt.People.People(ctx, ids)
		if err != nil {
			return err
		}
		m := mine{l, []string{}}
		for _, i := range ids {
			if p, ok := people[i]; ok {
				m.Handles = append(m.Handles, p.Handle)
			}
		}
		lists = append(lists, m)
	}
	followed, err := s.Followed(ctx, v)
	if err != nil {
		return err
	}
	return f.JSON("lists.json", struct {
		Lists    []mine `json:"lists"`
		Followed []List `json:"followed"`
	}{lists, followed})
}

// Erase deletes the lists of a person, and takes the person off the lists of others.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{
		"DELETE FROM list_member WHERE person = ?",
		"DELETE FROM list_member WHERE list IN (SELECT id FROM list_list WHERE author = ?)",
		"DELETE FROM list_follow WHERE person = ?",
		"DELETE FROM list_follow WHERE list IN (SELECT id FROM list_list WHERE author = ?)",
		"DELETE FROM list_list WHERE author = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

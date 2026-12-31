package want

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Readers says who can see the shelf of a person: the books that they learned, and how far they are in the other ones. What they want to learn is never on it.
type Readers string

// The people who can see a shelf.
const (
	Me        Readers = "me" // nobody else. Each person starts with it
	Followers Readers = "followers"
	Everybody Readers = "everybody"
)

// readers returns the choice that an audience came from.
func readers(a access.Audience) Readers {
	switch a.Level {
	case access.Public:
		return Everybody
	case access.Space:
		return Followers
	}
	return Me
}

// Readers returns who can see the shelf of the viewer.
func (s *Service) Readers(ctx context.Context, v access.Viewer) (Readers, error) {
	if !v.SignedIn() {
		return "", errSignIn
	}
	a, err := s.audience(ctx, v.User)
	return readers(a), err
}

// Show changes who can see the shelf of the viewer.
func (s *Service) Show(ctx context.Context, v access.Viewer, to Readers) error {
	var a access.Audience
	switch to {
	case Me:
	case Followers:
		a = access.In(v.User) // the followers of a person are the space with the id of the person
	case Everybody:
		a = access.Everybody
	default:
		return errs.Field("who", "choose %q, %q or %q", Me, Followers, Everybody)
	}
	if err := s.may(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO want_shelf (person, aud, aud_id) VALUES (?, ?, ?) ON CONFLICT (person) DO UPDATE SET aud = excluded.aud, aud_id = excluded.aud_id", v.User, a.Level, a.Space)
		return err
	})
}

func (s *Service) audience(ctx context.Context, person id.ID) (a access.Audience, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err := tx.All[access.Audience]("SELECT aud, aud_id FROM want_shelf WHERE person = ?", person)
		if len(rows) > 0 {
			a = rows[0]
		}
		return err
	})
	return a, err
}

// Shelf returns the books that a person learned, the last one first. Open is false when the viewer may not see the shelf. The caller must ask whether one of the two blocked the other.
func (s *Service) Shelf(ctx context.Context, v access.Viewer, person id.ID) (list []Learned, open bool, err error) {
	a, err := s.audience(ctx, person)
	if err != nil || !v.CanRead(person, a) {
		return nil, false, err
	}
	list, err = s.had(ctx, person)
	return list, err == nil, err
}

package account

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Anybody is People for moderators. It finds a person whose account is closed too.
func (s *Service) Anybody(ctx context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := make(map[id.ID]access.Person, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	return out, s.db.Read(ctx, func(tx *db.Tx) error {
		for u, err := range tx.Rows[user]("SELECT "+userColumns+" FROM account_user WHERE id {{in ids}}", db.List(ids)) {
			if err != nil {
				return err
			}
			out[u.ID] = s.person(u)
		}
		return nil
	})
}

// Staff returns the moderators and the owners.
func (s *Service) Staff(ctx context.Context) (list []id.ID, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[id.ID]("SELECT id FROM account_user WHERE role IN (?, ?) AND "+visible+" ORDER BY id", int(Moderator), int(Owner))
		return err
	})
	return list, err
}

// Copy returns the card of a person and the text of the profile, for a report to the moderators.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	person, ok := object.ID()
	if !ok {
		if person, err = s.FindAny(ctx, object.Key); err != nil {
			return card, "", err
		}
	}
	var u user
	var links []Place
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if u, err = tx.One[user]("SELECT "+userColumns+" FROM account_user WHERE id = ?", person); err != nil {
			return err
		}
		links, err = places(tx, person)
		return err
	})
	if err != nil {
		return card, "", err
	}
	text = u.Name
	if u.Bio != "" {
		text += "\n\n" + u.Bio
	}
	for _, p := range links {
		text += "\n" + p.URL
	}
	return ref.Card{Ref: ref.Of(ref.User, u.ID), Title: "@" + u.Handle, Subtitle: u.Name, URL: "/@" + u.Handle, Author: u.ID}, text, nil
}

// Close stops an account for a reason that the person sees, and ends its sessions and tokens. An empty reason opens it again. It is for the host.
func (s *Service) Close(ctx context.Context, person id.ID, reason string) error {
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.Shut(tx, person, reason) })
}

// Shut is Close in a transaction of the caller. It is for moderators.
func (s *Service) Shut(tx *db.Tx, person id.ID, reason string) error {
	if _, err := tx.Exec("UPDATE account_user SET closed = ? WHERE id = ?", reason, person); err != nil {
		return err
	}
	if reason == "" {
		return nil
	}
	return signOutAll(tx, person)
}

// Closed checks the password of a person whose account a moderator closed, so that the person can ask for another look.
func (s *Service) Closed(ctx context.Context, handle, password string, dev Device) (id.ID, error) {
	u, err := s.enter(ctx, handle, password, dev)
	if err != nil {
		return 0, err
	}
	if u.Closed == "" {
		return 0, errs.New(errs.Conflict, "this account is open, so you can sign in")
	}
	return u.ID, nil
}

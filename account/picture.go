package account

import (
	"context"
	"errors"
	"io"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// PicturePath is the start of the address of the picture of a person. The route is in account/accountapi.
const PicturePath = "/api/v1/avatars/"

// Pictures says whether people can have a picture.
func (s *Service) Pictures() bool { return s.opt.Pictures != nil }

// SetPicture gives a person a new picture. The old one goes away.
func (s *Service) SetPicture(ctx context.Context, v access.Viewer, r io.Reader) error {
	if s.opt.Pictures == nil {
		return errs.New(errs.Off, "people have no pictures here")
	}
	p, err := s.opt.Pictures.AddSquare(ctx, v, r)
	if err != nil {
		if e, ok := errors.AsType[*errs.Error](err); ok && (e.Kind == errs.Invalid || e.Kind == errs.TooLarge) {
			return &errs.Error{Kind: e.Kind, Field: "picture", Msg: e.Msg, Format: e.Format, Args: e.Args, Err: e.Err}
		}
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := s.opt.Pictures.Take(tx, v.User, []id.ID{p.ID}); err != nil {
			return err
		}
		return s.swap(tx, v.User, p.ID.String())
	})
}

// RemovePicture takes the picture of a person away.
func (s *Service) RemovePicture(ctx context.Context, person id.ID) error {
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.NoPicture(tx, person) })
}

// NoPicture is RemovePicture in a transaction of the caller. It is for moderators.
func (s *Service) NoPicture(tx *db.Tx, person id.ID) error { return s.swap(tx, person, "") }

func (s *Service) swap(tx *db.Tx, person id.ID, name string) error {
	old, err := tx.One[string]("SELECT picture FROM account_user WHERE id = ?", person)
	if err != nil {
		return err
	}
	if old != "" && s.opt.Pictures != nil {
		x, err := id.Parse(old)
		if err != nil {
			return err
		}
		if err := s.opt.Pictures.Drop(tx, []id.ID{x}); err != nil {
			return err
		}
	}
	_, err = tx.Exec("UPDATE account_user SET picture = ? WHERE id = ?", name, person)
	return err
}

// Picture opens the picture of a person. Everybody can see it while the account is open, and a moderator can always see it.
func (s *Service) Picture(ctx context.Context, v access.Viewer, x id.ID) (*blob.Content, error) {
	if s.opt.Pictures != nil {
		where := visible
		if v.Staff {
			where = "1 = 1"
		}
		var n int
		err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			n, err = tx.One[int]("SELECT COUNT(*) FROM account_user WHERE picture = ? AND picture <> '' AND "+where, x.String())
			return err
		})
		if err != nil {
			return nil, err
		}
		if n > 0 {
			return s.opt.Pictures.Open(ctx, x, false)
		}
	}
	return nil, errs.New(errs.NotFound, "this picture does not exist, or you cannot see it")
}

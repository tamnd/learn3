package post

import (
	"cmp"
	"context"
	"strings"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/blob"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// The limits of the pictures in a post.
const (
	MaxPictures = 4
	MaxAlt      = 1000 // characters in the description of a picture
)

// Picture is a picture of a post.
type Picture struct {
	N      int    `json:"n"` // its number in the post, from 1
	Alt    string `json:"alt,omitzero"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Large  bool   `json:"large,omitzero"` // there is one with more pixels
}

// Attach names a picture that the author added before, with a description for a person who cannot see it.
type Attach struct {
	ID  id.ID  `json:"id"`
	Alt string `json:"alt"`
}

// Pictures returns the feature that keeps the pictures. It is nil when posts have no pictures.
func (s *Service) Pictures() *blob.Pictures { return s.opt.Pictures }

func cleanAlt(field, alt string) (string, error) {
	alt = strings.Join(strings.Fields(strings.ToValidUTF8(alt, "")), " ")
	if n := utf8.RuneCountInString(alt); n > MaxAlt {
		return "", errs.Field(field, "a description has at most %d characters, and this one has %d", MaxAlt, n)
	}
	return alt, nil
}

// attach checks the pictures of a new post.
func (s *Service) attach(list []Attach) (ids []id.ID, alts []string, err error) {
	if len(list) == 0 {
		return nil, nil, nil
	}
	if s.opt.Pictures == nil {
		return nil, nil, errs.Field("pictures", "posts have no pictures on this site")
	}
	if len(list) > MaxPictures {
		return nil, nil, errs.Field("pictures", "a post has at most %d pictures", MaxPictures)
	}
	for _, a := range list {
		alt, err := cleanAlt("pictures", a.Alt)
		if err != nil {
			return nil, nil, err
		}
		ids, alts = append(ids, a.ID), append(alts, alt)
	}
	return ids, alts, nil
}

func (s *Service) take(tx *db.Tx, post, author id.ID, ids []id.ID, alts []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := s.opt.Pictures.Take(tx, author, ids); err != nil {
		return err
	}
	for i, x := range ids {
		if _, err := tx.Exec("INSERT INTO post_picture (post, n, picture, alt) VALUES (?, ?, ?, ?)", post, i+1, x, alts[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) drop(tx *db.Tx, post id.ID) error {
	list, err := tx.All[id.ID]("SELECT picture FROM post_picture WHERE post = ?", post)
	if err != nil || len(list) == 0 {
		return err
	}
	if s.opt.Pictures != nil {
		if err := s.opt.Pictures.Drop(tx, list); err != nil {
			return err
		}
	}
	_, err = tx.Exec("DELETE FROM post_picture WHERE post = ?", post)
	return err
}

type attached struct {
	Post    id.ID
	N       int
	Picture id.ID
	Alt     string
}

func (s *Service) attached(ctx context.Context, posts []id.ID) (list []attached, err error) {
	if s.opt.Pictures == nil || len(posts) == 0 {
		return nil, nil
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[attached]("SELECT post, n, picture, alt FROM post_picture WHERE post {{in ids}} ORDER BY post, n", db.List(posts))
		return err
	})
	return list, err
}

// pictures returns the pictures of posts.
func (s *Service) pictures(ctx context.Context, posts []id.ID) (map[id.ID][]Picture, error) {
	list, err := s.attached(ctx, posts)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	ids := make([]id.ID, len(list))
	for i, a := range list {
		ids[i] = a.Picture
	}
	found, err := s.opt.Pictures.Get(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[id.ID][]Picture{}
	for _, a := range list {
		if p, ok := found[a.Picture]; ok {
			out[a.Post] = append(out[a.Post], Picture{a.N, a.Alt, p.Width, p.Height, p.Large})
		}
	}
	return out, nil
}

// newAlts checks the new descriptions of an edit. It returns nil when they are the ones that the post has.
func newAlts(old []attached, alts []string) ([]string, error) {
	if alts == nil {
		return nil, nil
	}
	if len(alts) != len(old) {
		return nil, errs.Field("alts", "the post has %d pictures, and there are %d descriptions", len(old), len(alts))
	}
	changed, out := false, make([]string, len(alts))
	for i, a := range alts {
		alt, err := cleanAlt("alts", a)
		if err != nil {
			return nil, err
		}
		out[i] = alt
		changed = changed || alt != old[i].Alt
	}
	if !changed {
		return nil, nil
	}
	return out, nil
}

// Picture opens a picture of a post that the viewer can read, by its number from 1. Large is the one with more pixels, when there is one.
func (s *Service) Picture(ctx context.Context, v access.Viewer, post id.ID, n int, large bool) (*blob.Content, error) {
	if _, err := s.one(ctx, v, post); err != nil {
		if errs.KindOf(err) != errs.NotFound || !v.Staff || s.opt.Looks == nil {
			return nil, err
		}
		if yes, wrong := s.opt.Looks(ctx, v, ref.Of(ref.Post, post)); wrong != nil || !yes {
			return nil, cmp.Or(wrong, err)
		}
	}
	list, err := s.attached(ctx, []id.ID{post})
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if a.N == n {
			return s.opt.Pictures.Open(ctx, a.Picture, large)
		}
	}
	return nil, errs.New(errs.NotFound, "this picture does not exist, or you cannot see it")
}

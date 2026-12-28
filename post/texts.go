package post

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Texts returns the texts of the posts with an id between two others, the lowest id first, for a search. There is no filter for a viewer: each text says who can read it.
func (s *Service) Texts(ctx context.Context, from, to id.ID, limit int) ([]access.Text, error) {
	type row struct {
		ID, Author id.ID
		access.Audience
		Body, Lang string
	}
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT p.id, p.author, p.aud, p.aud_id, p.body, p.lang FROM post_post p WHERE p.id >= ? AND p.id <= ? AND p.deleted = 0 ORDER BY p.id LIMIT ?", from, to, limit)
		return err
	})
	out := make([]access.Text, len(rows))
	for i, r := range rows {
		d, _ := doc.Parse(r.Body, s.profile)
		out[i] = access.Text{Ref: ref.Of(ref.Post, r.ID), Author: r.Author, Audience: r.Audience, Lang: r.Lang, Body: d.Mixed(), At: r.ID}
	}
	return out, err
}

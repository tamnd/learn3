package note

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Texts returns the texts of the notes with an id between two others, the lowest id first, for a search. The notes in the bin are not there. There is no filter for a viewer: each text says who can read it, and for a note that is its author.
func (s *Service) Texts(ctx context.Context, from, to id.ID, limit int) ([]access.Text, error) {
	type row struct {
		ID, Author id.ID
		access.Audience
		Title, Body string
	}
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row]("SELECT t.id, t.author, t.aud, t.aud_id, t.title, t.body FROM note_note t WHERE t.id >= ? AND t.id <= ? AND t.deleted = 0 ORDER BY t.id LIMIT ?", from, to, limit)
		return err
	})
	out := make([]access.Text, len(rows))
	for i, r := range rows {
		title, _ := doc.Parse(r.Title, doc.Line)
		body, _ := doc.Parse(r.Body, s.profile)
		out[i] = access.Text{Ref: ref.Of(ref.Note, r.ID), Author: r.Author, Audience: r.Audience, Title: title.Mixed(), Body: body.Mixed(), At: r.ID}
	}
	return out, err
}

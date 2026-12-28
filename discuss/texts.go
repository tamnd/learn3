package discuss

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Texts returns the texts of one kind, ref.Thread or ref.Comment, with an id between two others, the lowest id first, for a search. There is no filter for a viewer: each text says who can read it. Resolve knows more, as whether the article above a comment is still there, so a search asks it for the card of each text that it shows.
//
// A search must not show the solution of an exercise. So a proof, the checks of a proof, and an answer with a solution are not there, and what a person tried is not a part of the question.
func (s *Service) Texts(ctx context.Context, kind ref.Kind, from, to id.ID, limit int) ([]access.Text, error) {
	type row struct {
		ID, Author id.ID
		access.Audience
		Hidden            bool
		Title, Body, Lang string
	}
	query := "SELECT t.id, t.author, t.aud, t.aud_id, t.hidden, t.title, t.body, t.lang FROM discuss_thread t WHERE t.id >= ? AND t.id <= ? AND t.deleted = 0 AND t.kind IN ('question', 'discussion', 'erratum') ORDER BY t.id LIMIT ?"
	if kind == ref.Comment {
		query = `SELECT c.id, c.author, t.aud, t.aud_id, c.hidden, '' AS title, c.body, c.lang FROM discuss_comment c JOIN discuss_thread t ON t.id = c.thread
			WHERE c.id >= ? AND c.id <= ? AND c.deleted = 0 AND t.kind <> 'proof' AND c.gives <> 'solution'
			AND NOT EXISTS (SELECT 1 FROM discuss_comment a WHERE a.id = c.reply_to AND a.gives = 'solution') ORDER BY c.id LIMIT ?`
	}
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row](query, from, to, limit)
		return err
	})
	out := make([]access.Text, len(rows))
	for i, r := range rows {
		if r.Hidden {
			r.Audience = access.Audience{}
		}
		title, _ := doc.Parse(r.Title, doc.Line)
		body, _ := doc.Parse(r.Body, s.profile)
		out[i] = access.Text{Ref: ref.Of(kind, r.ID), Author: r.Author, Audience: r.Audience, Lang: r.Lang, Title: title.Mixed(), Body: body.Mixed(), At: r.ID}
	}
	return out, err
}

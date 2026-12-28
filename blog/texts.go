package blog

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Texts returns the public texts of the articles with an id between two others, the lowest id first, for a search. A text that is not published is not there. There is no filter for a viewer: each text says who can read it.
func (s *Service) Texts(ctx context.Context, from, to id.ID, limit int) ([]access.Text, error) {
	var rows []public
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[public](selected+revision+joined+"t.id >= ? AND t.id <= ? ORDER BY t.id LIMIT ?", from, to, limit)
		return err
	})
	out := make([]access.Text, len(rows))
	for i, a := range rows {
		title, _ := doc.Parse(a.Title, doc.Line)
		var summary doc.Mixed
		summary.Text(a.Summary)
		body := s.parse(a.Body).Mixed()
		if first := summary.String(); first != "" {
			body = first + "\n" + body
		}
		out[i] = access.Text{Ref: ref.Of(ref.Article, a.ID), Author: a.Author, Audience: a.Audience, Lang: a.Lang, Title: title.Mixed(), Body: body, At: a.Published}
	}
	return out, err
}

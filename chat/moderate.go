package chat

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// found returns the message of a reference with its space, for a moderator. There is no filter for a viewer.
func found(tx *db.Tx, object ref.Ref) (p Place, m messageRow, err error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Message {
		return p, m, errGone
	}
	if m, err = message(tx, x); err != nil {
		return p, m, err
	}
	p.ID = m.Space
	if p.Audience, err = tx.One[access.Audience]("SELECT aud, aud_id FROM chat_space WHERE id = ?", m.Space); err != nil {
		return p, m, err
	}
	if p.Audience == (access.Audience{}) {
		return p, m, errGone // the channel was deleted, and its messages go away soon
	}
	// Each person with an open page of a conversation read or wrote something in it, so the signal finds them here.
	people, err := tx.All[id.ID](`SELECT r.person FROM chat_read r JOIN chat_topic t ON t.id = r.topic WHERE t.id = ? AND t.mark = ?
		UNION SELECT m.author FROM chat_message m JOIN chat_topic t ON t.id = m.topic WHERE t.id = ? AND t.mark = ? AND m.author <> 0 ORDER BY 1`, m.Topic, single, m.Topic, single)
	for _, x := range people {
		p.People = append(p.People, access.Person{ID: x})
	}
	return p, m, err
}

// Copy returns the card and the text of a message for a report to the moderators. There is no filter for a viewer. The author of a message of a webhook is the person who made the webhook.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	var m messageRow
	author := id.ID(0)
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if _, m, err = found(tx, object); err != nil {
			return err
		}
		author = m.Author
		maker, err := tx.One[id.ID]("SELECT maker FROM chat_hook WHERE id = ?", m.Author)
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		author = maker
		return err
	})
	if err != nil {
		return card, "", err
	}
	return ref.Card{Ref: ref.Of(ref.Message, m.ID), Title: s.words(m.Body, fewWords), URL: MessageURL(m.ID), Author: author}, m.Body, nil
}

// Hide hides a message from everybody but its author, or shows it again. Its place stays, and the answers of other people too.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	p, m, err := found(tx, object)
	if err != nil || m.Held.IsZero() != hide {
		return err
	}
	var at time.Time
	if hide {
		at = s.now()
	}
	if _, err := tx.Exec("UPDATE chat_message SET held = ? WHERE id = ?", at, m.ID); err != nil {
		return err
	}
	return changed(tx, p, m.Topic, m.ID)
}

// Remove deletes a message for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	p, m, err := found(tx, object)
	if err != nil {
		return err
	}
	return s.remove(tx, p, 0, m)
}

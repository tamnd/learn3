package discuss

import (
	"context"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// find reads the question or the comment of a reference. For a comment it also returns the question or the room. Nobody can report a room. There is no filter for a viewer.
func find(tx *db.Tx, object ref.Ref) (t thread, c *comment, err error) {
	x, ok := object.ID()
	switch {
	case ok && object.Kind == ref.Thread:
		t, err = threadRow(tx, x)
		if err == nil && (!t.Deleted.IsZero() || t.Kind.Room()) {
			err = errGone
		}
		return t, nil, err
	case ok && object.Kind == ref.Comment:
		one, err := commentRow(tx, x)
		if err != nil {
			return t, nil, err
		}
		t, err = threadRow(tx, one.Thread)
		return t, &one, err
	}
	return t, nil, errGone
}

// show fills a room with what everybody can see of it. The title stays empty when the thing is not public any more.
func (s *Service) show(ctx context.Context, lang string, t *thread) error {
	if !t.Kind.Room() {
		return nil
	}
	_, err := s.enter(ctx, access.Viewer{Lang: lang}, t)
	if errs.KindOf(err) == errs.NotFound {
		return nil
	}
	return err
}

// Copy returns the card and the text of a question, an answer or a reply for a report to the moderators. There is no filter for a viewer.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (card ref.Card, text string, err error) {
	var t thread
	var c *comment
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		t, c, err = find(tx, object)
		return err
	})
	if err == nil {
		err = s.show(ctx, "", &t)
	}
	if err != nil {
		return card, "", err
	}
	title := plain(t.Title)
	if t.Kind == Erratum {
		errata, err := s.errata(ctx, []thread{t})
		if err != nil {
			return card, "", err
		}
		if q := errata[t.ID].Quote; q != "" {
			t.Body = "> " + doc.Unquote(q) + "\n\n" + t.Body
		}
		t.Title = "" // it is the first line of the text
	}
	if title == "" && (t.Kind == Erratum || t.Kind == Proof) {
		names, err := s.headings(ctx, access.Viewer{}, []ref.Ref{t.About})
		if err != nil {
			return card, "", err
		}
		title = names[t.About]
	}
	if c != nil {
		judged, err := s.judged(ctx, t, []comment{*c})
		if err != nil {
			return card, "", err
		}
		c.Body = whole(c.Body, judged[c.ID].remarks)
		return ref.Card{Ref: ref.Of(ref.Comment, c.ID), Title: title, URL: commentURL(c.ID), Author: c.Author, Helps: true}, c.Body, nil
	}
	return ref.Card{Ref: ref.Of(ref.Thread, t.ID), Title: title, URL: address(t.ID), Author: t.Author}, strings.TrimSpace(t.Title + "\n\n" + strings.TrimSpace(t.Body+"\n\n"+t.Tried)), nil
}

// Inspect returns a question, or a comment with its question, as the author sees it. The comment is nil for a question. It is for a moderator with a report, and the caller must check that.
func (s *Service) Inspect(ctx context.Context, lang string, object ref.Ref) (Thread, *Comment, error) {
	var t thread
	var c *comment
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		t, c, err = find(tx, object)
		return err
	})
	if err == nil {
		err = s.show(ctx, lang, &t)
	}
	if err != nil {
		return Thread{}, nil, err
	}
	question, err := s.showThread(ctx, access.Viewer{User: t.Author, Lang: lang}, t)
	if err != nil || c == nil {
		return question, nil, err
	}
	out, err := s.showComment(ctx, access.Viewer{User: c.Author, Lang: lang}, t, *c)
	return question, &out, err
}

// Hide hides a question, an answer or a reply from everybody but its author, or shows it again. The answers and the replies of other people stay.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	t, c, err := find(tx, object)
	if err != nil {
		return err
	}
	if c == nil {
		if t.Hidden == hide {
			return nil
		}
		if _, err := tx.Exec("UPDATE discuss_thread SET hidden = ? WHERE id = ?", hide, t.ID); err != nil {
			return err
		}
		t.Hidden = hide
		_, body := s.render(t.Body)
		_, tried := s.render(t.Tried)
		return s.asked(tx, "thread.edited", 0, t, Details{}, body, tried)
	}
	if c.Hidden == hide {
		return nil
	}
	if _, err := tx.Exec("UPDATE discuss_comment SET hidden = ? WHERE id = ?", hide, c.ID); err != nil {
		return err
	}
	if err := count(tx, t.ID); err != nil {
		return err
	}
	c.Hidden = hide
	_, d := s.render(c.Body)
	if err := s.said(tx, "comment.edited", 0, t, *c, Details{}, d); err != nil {
		return err
	}
	return s.settle(tx, t.ID)
}

// Remove deletes a question, an answer or a reply for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	t, c, err := find(tx, object)
	switch {
	case err != nil:
		return err
	case c != nil:
		return s.removeComment(tx, 0, t, *c)
	}
	return s.removeThread(tx, 0, t)
}

// commentURL returns the address of a comment. It leads to the page of the question that has it.
func commentURL(x id.ID) string { return "/comments/" + x.String() }

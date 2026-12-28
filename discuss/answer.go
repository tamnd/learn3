package discuss

import (
	"cmp"
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Say is a new answer, or a new reply.
type Say struct {
	Text    string `json:"text"`
	ReplyTo id.ID  `json:"reply_to"` // an answer or a reply. Without it, the text is an answer to the question
	Gives   Gives  `json:"gives"`    // hint or solution, for an answer to a question about an exercise
	Lang    string `json:"lang"`     // the language of the text, as "en"
}

// Say publishes an answer or a reply.
func (s *Service) Say(ctx context.Context, v access.Viewer, thread id.ID, n Say) (Comment, error) {
	if err := s.mayWrite(ctx, v); err != nil {
		return Comment{}, err
	}
	t, err := s.place(ctx, v, thread)
	switch {
	case err != nil:
		return Comment{}, err
	case !t.Deleted.IsZero():
		return Comment{}, errs.New(errs.Denied, "this text is not here any more, so nobody can answer it")
	case t.Hidden:
		return Comment{}, errHidden
	}
	return s.say(ctx, v, t, n)
}

// say publishes a text in a thread that the viewer can open. A room without a row gets one.
func (s *Service) say(ctx context.Context, v access.Viewer, t thread, n Say) (_ Comment, err error) {
	if t.Closed {
		return Comment{}, errClosed
	}
	if err := t.silent(); err != nil {
		return Comment{}, err
	}
	c := comment{ID: s.opt.IDs.Next(), Thread: t.ID, Author: v.User, Gives: n.Gives, HTMLVersion: doc.Version, Version: 1}
	var det Details
	if n.ReplyTo != 0 {
		to, err := s.oneComment(ctx, v, t, n.ReplyTo)
		if err != nil {
			return Comment{}, err
		}
		if to.Thread != t.ID {
			return Comment{}, errNoText
		}
		if to.ReplyTo != 0 {
			if to, err = s.oneComment(ctx, v, t, to.ReplyTo); err != nil {
				return Comment{}, err
			}
		}
		if to.Hidden {
			return Comment{}, errHidden
		}
		c.ReplyTo, det.AnswerAuthor = to.ID, to.Author
	}
	if err := gives(t, c); err != nil {
		return Comment{}, err
	}
	if c.Body, err = c.text(n.Text); err != nil {
		return Comment{}, err
	}
	if c.Lang, err = language(v, n.Lang); err != nil {
		return Comment{}, err
	}
	var d *doc.Doc
	c.HTML, d = s.render(c.Body)
	if det.Mentions, err = s.mentions(ctx, v.User, d); err != nil {
		return Comment{}, err
	}
	if err := s.opt.Pace.Person(v.User, 2); err != nil {
		return Comment{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if t.Channel == 0 {
			if err := s.newcomer(tx, v, true); err != nil {
				return err
			}
		}
		if err := s.open(tx, &t); err != nil {
			return err
		}
		c.Thread = t.ID
		if err := fits(tx, t, c); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO discuss_comment (id, thread, reply_to, author, gives, body, html, html_v, lang, version, edited, hidden, deleted) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 0, 0)",
			c.ID, c.Thread, c.ReplyTo, c.Author, c.Gives, c.Body, c.HTML, c.HTMLVersion, c.Lang); err != nil {
			return err
		}
		if err := count(tx, c.Thread); err != nil {
			return err
		}
		return s.said(tx, "comment.created", v.User, t, c, det, d)
	})
	if err != nil {
		return Comment{}, err
	}
	return s.showComment(ctx, v, t, c)
}

// text cleans the text of an answer or a reply.
func (c comment) text(body string) (string, error) {
	most := MaxText
	if c.ReplyTo != 0 {
		most = MaxReply
	}
	body, err := text("text", body, most)
	if err == nil && body == "" {
		err = errs.Field("text", "the text is empty")
	}
	return body, err
}

// gives checks what an answer gives.
func gives(t thread, c comment) error {
	switch c.Gives {
	case "":
		return nil
	case Hint, Solution:
		if c.ReplyTo == 0 && t.Kind == Question && t.About.Kind == ref.Exercise {
			return nil
		}
		return errs.Field("gives", "only an answer to a question about an exercise is a hint or a solution")
	}
	return errs.Field("gives", "an answer gives a hint or a solution")
}

// fits checks that the place for a comment is still there and open, and that it is not full.
func fits(tx *db.Tx, t thread, c comment) error {
	const open = "SELECT COUNT(*) FROM "
	n, err := tx.One[int](open+"discuss_thread WHERE id = ? AND deleted = 0 AND hidden = 0 AND closed = 0", c.Thread)
	if err != nil {
		return err
	}
	switch {
	case n == 0 && (t.Kind.Room() || t.Channel != 0):
		return errClosed
	case n == 0:
		return errGone
	}
	if c.ReplyTo != 0 {
		if n, err = tx.One[int](open+"discuss_comment WHERE id = ? AND deleted = 0 AND hidden = 0", c.ReplyTo); err != nil {
			return err
		}
		if n == 0 {
			return errNoText
		}
	}
	if n, err = tx.One[int](open+"discuss_comment WHERE thread = ? AND reply_to = ?", c.Thread, c.ReplyTo); err != nil {
		return err
	}
	switch {
	case t.Kind != Question && c.ReplyTo == 0 && n >= MaxComments:
		return errs.New(errs.Denied, "there are %d comments here, and there is no room for more", n)
	case t.Kind == Question && c.ReplyTo == 0 && n >= MaxAnswers:
		return errs.New(errs.Denied, "this question has %d answers, and there is no room for more", n)
	case c.ReplyTo != 0 && n >= MaxReplies:
		return errs.New(errs.Denied, "this text has %d replies, and there is no room for more", n)
	}
	return nil
}

// Edit has the new text of an answer or a reply.
type Edit struct {
	Text    string `json:"text"`
	Gives   *Gives `json:"gives"`   // nil leaves it as it is
	Version int    `json:"version"` // the version that the author saw
}

// Edit changes an answer or a reply. A check changes with Check. The old text stays in the history. A change of what it gives makes no version.
func (s *Service) Edit(ctx context.Context, v access.Viewer, x id.ID, n Edit) (Comment, error) {
	old, t, err := s.myComment(ctx, v, x)
	if err != nil {
		return Comment{}, err
	}
	if err := s.inForum(ctx, v, &t); err != nil {
		return Comment{}, err
	}
	if err := cmp.Or(s.mayWrite(ctx, v), t.silent()); err != nil {
		return Comment{}, err
	}
	if t.Kind == Proof {
		if _, was, err := s.mine(ctx, v, t.ID); err != nil || was.Comment == x {
			return Comment{}, cmp.Or(err, errAsCheck)
		}
	}
	c := old
	if n.Gives != nil {
		c.Gives = *n.Gives
		if err := gives(t, c); err != nil {
			return Comment{}, err
		}
	}
	if c.Body, err = c.text(n.Text); err != nil {
		return Comment{}, err
	}
	switch {
	case c.Body == old.Body && c.Gives == old.Gives:
		return s.showComment(ctx, v, t, c)
	case n.Version != old.Version:
		return Comment{}, errChanged
	}
	var d *doc.Doc
	c.HTML, d = s.render(c.Body)
	c.HTMLVersion = doc.Version
	if c.Body != old.Body {
		c.Edited = s.now()
		c.Version++
	}
	var det Details
	if det.Mentions, err = s.mentions(ctx, v.User, d); err != nil {
		return Comment{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Comment{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE discuss_comment SET gives = ?, body = ?, html = ?, html_v = ?, version = ?, edited = ? WHERE id = ? AND version = ? AND deleted = 0",
			c.Gives, c.Body, c.HTML, c.HTMLVersion, c.Version, c.Edited, c.ID, old.Version)
		if err != nil {
			return err
		}
		if n == 0 {
			return errChanged
		}
		if c.Version != old.Version {
			if err := keep(tx, old.ID, old.Version, "", old.Body, "", old.Edited); err != nil {
				return err
			}
		}
		return s.said(tx, "comment.edited", v.User, t, c, det, d)
	})
	if err != nil {
		return Comment{}, err
	}
	return s.showComment(ctx, v, t, c)
}

// DeleteComment deletes an answer, a comment or a reply. One with replies leaves an empty place above them. The author of an article can delete each comment under it, and a person with the right can delete each one in the threads of a channel.
func (s *Service) DeleteComment(ctx context.Context, v access.Viewer, x id.ID) error {
	c, t, err := s.myComment(ctx, v, x)
	if errs.KindOf(err) == errs.Denied {
		if _, room, e := s.both(ctx, v, x); e == nil && (room.mine(v) || room.tends()) {
			t, err = room, nil
		}
	}
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.removeComment(tx, v.User, t, c) })
}

// noComment takes everything of its author out of a comment.
const noComment = "UPDATE discuss_comment SET author = 0, gives = '', body = '', html = '', lang = '', edited = 0, hidden = 0, deleted = ?"

// removeComment deletes an answer or a reply for its author or for a moderator.
func (s *Service) removeComment(tx *db.Tx, actor id.ID, t thread, c comment) error {
	n, err := tx.Exec(noComment+" WHERE id = ? AND deleted = 0", s.now(), c.ID)
	if err != nil || n == 0 {
		return err
	}
	if _, err := tx.Exec("DELETE FROM discuss_version WHERE thing = ?", c.ID); err != nil {
		return err
	}
	if err := s.dropCheck(tx, actor, t, c); err != nil {
		return err
	}
	if err := sweep(tx, c.Thread); err != nil {
		return err
	}
	if err := s.said(tx, "comment.deleted", actor, t, c, Details{}); err != nil {
		return err
	}
	return s.settle(tx, c.Thread)
}

// commentRow reads an answer or a reply that is not deleted. There is no filter for a viewer.
func commentRow(tx *db.Tx, x id.ID) (comment, error) {
	list, err := tx.All[comment]("SELECT "+comments+" FROM discuss_comment c WHERE c.id = ? AND c.deleted = 0", x)
	if err == nil && len(list) == 0 {
		err = errNoText
	}
	if err != nil {
		return comment{}, err
	}
	return list[0], nil
}

// anyComment returns a comment that is not deleted, for a caller that checks the viewer.
func (s *Service) anyComment(ctx context.Context, x id.ID) (c comment, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		c, err = commentRow(tx, x)
		return err
	})
	return c, err
}

// oneComment returns a comment that is not deleted, and whose author the viewer can meet. The caller checks the question, and that the comment belongs to it.
func (s *Service) oneComment(ctx context.Context, v access.Viewer, t thread, x id.ID) (comment, error) {
	c, err := s.anyComment(ctx, x)
	if err != nil {
		return comment{}, err
	}
	if t.tends() {
		return c, nil
	}
	blocks, err := s.blocks(ctx, v, c.Author)
	if err == nil && blocks {
		err = errNoText
	}
	if err != nil {
		return comment{}, err
	}
	return c, nil
}

// both returns a comment and its question, when the viewer can read both.
func (s *Service) both(ctx context.Context, v access.Viewer, x id.ID) (comment, thread, error) {
	c, err := s.anyComment(ctx, x)
	if err != nil {
		return comment{}, thread{}, err
	}
	t, err := s.place(ctx, v, c.Thread)
	if err != nil {
		return comment{}, thread{}, err
	}
	c, err = s.oneComment(ctx, v, t, x)
	return c, t, err
}

// myComment returns a comment that the viewer wrote, with its question. The question can be deleted, because an author can always take a text back. It can also be a question of a person who blocked the author later.
func (s *Service) myComment(ctx context.Context, v access.Viewer, x id.ID) (comment, thread, error) {
	c, err := s.anyComment(ctx, x)
	if err != nil {
		return comment{}, thread{}, err
	}
	if !v.SignedIn() || c.Author != v.User {
		return c, thread{}, errs.New(errs.Denied, "only the author can change a text")
	}
	var t thread
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		t, err = threadRow(tx, c.Thread)
		return err
	})
	return c, t, err
}

package discuss

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Draft is a new question.
type Draft struct {
	Title string  `json:"title"` // the question in one line. It can have formulas
	Text  string  `json:"text"`
	Tried string  `json:"tried"` // what the asker tried. It helps other people to give the right hint
	About ref.Ref `json:"about"` // the thing that the question is about, as an exercise
	Lang  string  `json:"lang"`  // the language of the text, as "en"

	Channel id.ID `json:"channel"` // the channel of a group. Without it, everybody can read the question
	Kind    Kind  `json:"kind"`    // question, or discussion for a thread in a channel that is not a question. The default is a question
}

// title cleans the title of a question.
func title(s string) (string, error) {
	s, err := text("title", strings.Join(strings.Fields(s), " "), MaxTitle)
	if err == nil && s == "" {
		err = errs.Field("title", "write the question in one line")
	}
	return s, err
}

// Ask publishes a question, or starts another thread in a channel. Everybody can read a question that is not in a channel.
func (s *Service) Ask(ctx context.Context, v access.Viewer, n Draft) (Thread, error) {
	if err := s.mayWrite(ctx, v); err != nil {
		return Thread{}, err
	}
	t := thread{Kind: cmp.Or(n.Kind, Question), About: n.About, Channel: n.Channel}
	if t.Kind != Question && (t.Kind != Discussion || t.Channel == 0) {
		return Thread{}, errs.Field("kind", "a thread is a question, and in a channel it can also be a discussion")
	}
	if t.Channel != 0 {
		f, err := s.Forum(ctx, v, t.Channel)
		if err != nil {
			return Thread{}, err
		}
		if !f.Rights.Start || !f.Rights.Write {
			return Thread{}, errNoStart
		}
		t.forum = &f
	}
	if t.Kind == Discussion {
		n.Tried = ""
	}
	var err error
	if t.Title, err = title(n.Title); err != nil {
		return Thread{}, err
	}
	if t.Body, err = text("text", n.Text, MaxText); err != nil {
		return Thread{}, err
	}
	if t.Tried, err = text("tried", n.Tried, MaxText); err != nil {
		return Thread{}, err
	}
	if t.Lang, err = language(v, n.Lang); err != nil {
		return Thread{}, err
	}
	if _, err := s.About(ctx, v, n.About); err != nil {
		return Thread{}, err
	}
	return s.publish(ctx, v, t, Details{}, nil)
}

// publish writes a new question, a new report or a new proof. More writes the rest of it.
func (s *Service) publish(ctx context.Context, v access.Viewer, t thread, det Details, more func(tx *db.Tx, x id.ID) error) (_ Thread, err error) {
	t.ID = s.opt.IDs.Next()
	t.Author, t.Audience, t.Active, t.Version = v.User, access.Everybody, t.ID, 1
	if t.forum != nil {
		t.Audience = t.forum.Audience
	}
	var body, tried *doc.Doc
	t.HTML, body = s.draw(t.Kind, t.Body)
	t.TriedHTML, tried = s.render(t.Tried)
	t.HTMLVersion = doc.Version
	if det.Mentions, err = s.mentions(ctx, v.User, body, tried); err != nil {
		return Thread{}, err
	}
	if err := s.opt.Pace.Person(v.User, 2); err != nil {
		return Thread{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if t.Channel == 0 {
			if err := s.newcomer(tx, v, false); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO discuss_thread (id, author, aud, aud_id, kind, about, channel, title, body, tried, html, tried_html, html_v, lang, marked, answers, active, version, edited, hidden, deleted) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, 1, 0, 0, 0)",
			t.ID, t.Author, t.Level, t.Space, t.Kind, t.About, t.Channel, t.Title, t.Body, t.Tried, t.HTML, t.TriedHTML, t.HTMLVersion, t.Lang, t.Active); err != nil {
			return err
		}
		if more != nil {
			if err := more(tx, t.ID); err != nil {
				return err
			}
		}
		return s.asked(tx, "thread.created", v.User, t, det, body, tried)
	})
	if err != nil {
		return Thread{}, err
	}
	return s.showThread(ctx, v, t)
}

// About returns the card of a thing that a question can be about. It is nil for no thing, and when the program has no cards.
func (s *Service) About(ctx context.Context, v access.Viewer, about ref.Ref) (*ref.Card, error) {
	if s.opt.Cards == nil || about.IsZero() {
		return nil, nil
	}
	cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{about})
	if err != nil {
		return nil, err
	}
	c, ok := cards[about]
	if !ok {
		return nil, errs.Field("about", "this thing does not exist, or you cannot see it")
	}
	return &c, nil
}

// Change has the new texts of a question. A field that is nil stays as it is. A report has only the text, and a proof has no title.
type Change struct {
	Title   *string `json:"title"`
	Text    *string `json:"text"`
	Tried   *string `json:"tried"`
	Version int     `json:"version"` // the version that the asker saw
}

// Change changes a question, a report or a proof. A proof with a new text needs a new check. The old texts stay in the history, which everybody who sees the question can read.
func (s *Service) Change(ctx context.Context, v access.Viewer, thread id.ID, n Change) (Thread, error) {
	old, err := s.myThread(ctx, v, thread)
	if err != nil {
		return Thread{}, err
	}
	if err := cmp.Or(s.mayWrite(ctx, v), old.silent()); err != nil {
		return Thread{}, err
	}
	t := old
	most := MaxText
	switch t.Kind {
	case Erratum:
		n.Title, n.Tried = nil, nil
	case Proof:
		n.Title, most = nil, MaxProof
	case Discussion:
		n.Tried = nil
	}
	if n.Title != nil {
		if t.Title, err = title(*n.Title); err != nil {
			return Thread{}, err
		}
	}
	if n.Text != nil {
		if t.Body, err = text("text", *n.Text, most); err != nil {
			return Thread{}, err
		}
	}
	if n.Tried != nil {
		if t.Tried, err = text("tried", *n.Tried, MaxText); err != nil {
			return Thread{}, err
		}
	}
	if t.Kind == Erratum {
		if t.Body == "" {
			return Thread{}, errNoFault
		}
		t.Title = caption(t.About, t.Body)
	}
	if t.Kind == Proof && t.Body == "" {
		return Thread{}, errNoProof
	}
	switch {
	case t.Title == old.Title && t.Body == old.Body && t.Tried == old.Tried:
		return s.showThread(ctx, v, t)
	case n.Version != t.Version:
		return Thread{}, errChanged
	}
	var body, tried *doc.Doc
	t.HTML, body = s.draw(t.Kind, t.Body)
	t.TriedHTML, tried = s.render(t.Tried)
	t.HTMLVersion, t.Edited = doc.Version, s.now()
	t.Version++
	var det Details
	if det.Mentions, err = s.mentions(ctx, v.User, body, tried); err != nil {
		return Thread{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Thread{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE discuss_thread SET title = ?, body = ?, tried = ?, html = ?, tried_html = ?, html_v = ?, version = ?, edited = ? WHERE id = ? AND version = ? AND deleted = 0",
			t.Title, t.Body, t.Tried, t.HTML, t.TriedHTML, t.HTMLVersion, t.Version, t.Edited, t.ID, old.Version)
		if err != nil {
			return err
		}
		if n == 0 {
			return errChanged
		}
		if old.Kind == Erratum {
			old.Title = "" // it comes from the text
		}
		if t.Kind == Proof && t.Body != old.Body {
			if err := again(tx, t); err != nil {
				return err
			}
			t.Marked = 0
		}
		if err := keep(tx, old.ID, old.Version, old.Title, old.Body, old.Tried, old.Edited); err != nil {
			return err
		}
		return s.asked(tx, "thread.edited", v.User, t, det, body, tried)
	})
	if err != nil {
		return Thread{}, err
	}
	return s.showThread(ctx, v, t)
}

// keep stores an old text. A text with no edit is from the time of its thing.
func keep(tx *db.Tx, thing id.ID, n int, title, body, tried string, at time.Time) error {
	if at.IsZero() {
		at = thing.Time()
	}
	_, err := tx.Exec("INSERT INTO discuss_version (thing, n, title, body, tried, at) VALUES (?, ?, ?, ?, ?, ?)", thing, n, title, body, tried, at)
	return err
}

// Delete deletes a question, a report or a proof, and its history. When somebody answered it, the answers stay, below a place with no text and no name. In a channel, a person with the right can also delete the threads of other people.
func (s *Service) Delete(ctx context.Context, v access.Viewer, thread id.ID) error {
	t, err := s.myThread(ctx, v, thread)
	if errs.KindOf(err) == errs.Denied {
		if other, e := s.place(ctx, v, thread); e == nil && other.tends() {
			t, err = other, nil
		}
	}
	if err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return s.removeThread(tx, v.User, t) })
}

// noThread takes everything of the asker out of a question. The thing that it was about stays, because the page needs it to hide solutions.
const noThread = "UPDATE discuss_thread SET author = 0, title = '', body = '', tried = '', html = '', tried_html = '', lang = '', edited = 0, hidden = 0, deleted = ?"

// removeThread deletes a question for its author or for a moderator.
func (s *Service) removeThread(tx *db.Tx, actor id.ID, t thread) error {
	n, err := tx.Exec(noThread+" WHERE id = ? AND deleted = 0", s.now(), t.ID)
	if err != nil || n == 0 {
		return err
	}
	if _, err := tx.Exec("DELETE FROM discuss_version WHERE thing = ?", t.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(noErratum+" WHERE thread = ?", t.ID); err != nil {
		return err
	}
	if err := s.dropProof(tx, actor, t); err != nil {
		return err
	}
	if err := sweep(tx, t.ID); err != nil {
		return err
	}
	return s.asked(tx, "thread.deleted", actor, t, Details{})
}

// Mark marks the answer that solved the question. Only the asker can do it, also for an answer of their own. The author of a proof can mark a check that found a fault, and this says that they agree. Zero takes the mark away.
func (s *Service) Mark(ctx context.Context, v access.Viewer, thread, answer id.ID) error {
	t, err := s.myThread(ctx, v, thread)
	if err == nil && t.Kind != Question && t.Kind != Proof {
		err = errNoText
	}
	if err != nil || t.Marked == answer {
		return err
	}
	var c comment
	if answer != 0 {
		if c, err = s.oneComment(ctx, v, t, answer); err != nil {
			return err
		}
		if c.Thread != t.ID || c.ReplyTo != 0 || c.Hidden {
			return errNoText
		}
		if t.Kind == Proof {
			if err := s.agrees(ctx, answer); err != nil {
				return err
			}
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("UPDATE discuss_thread SET marked = ? WHERE id = ?", answer, t.ID); err != nil {
			return err
		}
		// Somebody can delete the answer while the mark is on its way. Then count takes it away again.
		if err := count(tx, t.ID); err != nil {
			return err
		}
		if answer != 0 {
			if err := s.said(tx, "comment.marked", v.User, t, c, Details{}); err != nil {
				return err
			}
		}
		return s.settle(tx, t.ID)
	})
}

var (
	errNotMine   = errs.New(errs.Denied, "only the person who asked can do this")
	errNotAuthor = errs.New(errs.Denied, "only the author can change a text")
)

// threadRow reads a question. There is no filter for a viewer.
func threadRow(tx *db.Tx, x id.ID) (thread, error) {
	list, err := tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.id = ?", x)
	if err == nil && len(list) == 0 {
		err = errGone
	}
	if err != nil {
		return thread{}, err
	}
	return list[0], nil
}

// place returns a question, a report, a proof or a room that the viewer can open. It can be hidden or deleted, and then only its answers are there to read.
func (s *Service) place(ctx context.Context, v access.Viewer, x id.ID) (t thread, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		t, err = threadRow(tx, x)
		return err
	})
	if err != nil {
		return thread{}, err
	}
	if t.Kind.Room() {
		_, err := s.enter(ctx, v, &t)
		return t, err
	}
	if err := s.inForum(ctx, v, &t); err != nil {
		return thread{}, err
	}
	if t.tends() {
		return t, nil
	}
	if t.forum == nil && !v.CanRead(t.Author, t.Audience) {
		return thread{}, errGone
	}
	blocks, err := s.blocks(ctx, v, t.Author)
	if err == nil && blocks {
		err = errGone
	}
	if err != nil {
		return thread{}, err
	}
	return t, nil
}

// blocks says that the viewer or the author blocked the other one.
func (s *Service) blocks(ctx context.Context, v access.Viewer, author id.ID) (bool, error) {
	if !v.SignedIn() || author == 0 || author == v.User {
		return false, nil
	}
	return s.opt.People.Blocks(ctx, v.User, author)
}

// myThread returns a question, a report or a proof that the viewer wrote.
func (s *Service) myThread(ctx context.Context, v access.Viewer, x id.ID) (thread, error) {
	t, err := s.place(ctx, v, x)
	switch {
	case err != nil:
		return thread{}, err
	case !t.Deleted.IsZero():
		return thread{}, errGone
	case !v.SignedIn() || t.Author != v.User:
		if t.Kind == Erratum || t.Kind == Proof {
			return thread{}, errNotAuthor
		}
		return thread{}, errNotMine
	}
	return t, nil
}

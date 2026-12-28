package discuss

import (
	"context"
	"math"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Discussion is a thread in a channel that is not a question. Its comments are in the order of time, and nobody marks one of them.
const Discussion Kind = "discussion"

// Forum is a channel with threads as one viewer sees it.
type Forum struct {
	ID       id.ID
	Name     string
	About    string          // some words about it
	Audience access.Audience // everybody who can read the threads
	Rights   ForumRights
	Since    id.ID // the id of the moment when the viewer joined. It is zero for a person who only looks
}

// ForumRights says what a viewer can do in a channel with threads.
type ForumRights struct {
	Read    bool
	History bool // also the texts from the time before the viewer joined
	Write   bool // answers, comments and replies
	Start   bool // new threads
	Delete  bool // the texts of other people. The person then also sees the texts of people whom they blocked
	Close   bool // no new answers in a thread
}

// floor is the id below which the viewer sees nothing.
func (f Forum) floor() id.ID {
	switch {
	case f.Rights.History:
		return 0
	case f.Since == 0:
		return math.MaxInt64
	}
	return f.Since
}

// May says what the viewer can do in a thread of a channel.
type May struct {
	Answer bool `json:"answer"` // also reply
	Edit   bool `json:"edit"`   // their own texts
	Delete bool `json:"delete"` // the texts of other people
	Close  bool `json:"close"`  // close the thread, and open it again
}

var (
	errNoForum = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errSilent  = errs.New(errs.Denied, "you cannot write in this channel")
	errNoStart = errs.New(errs.Denied, "you cannot start a thread in this channel")
	errNoClose = errs.New(errs.Denied, "only a person who looks after the channel can close a thread")
)

// Forum returns a channel with threads that the viewer can read.
func (s *Service) Forum(ctx context.Context, v access.Viewer, channel id.ID) (Forum, error) {
	if s.opt.Forums == nil || channel == 0 {
		return Forum{}, errNoForum
	}
	f, err := s.opt.Forums(ctx, v, channel)
	if err == nil && (f.ID != channel || !f.Rights.Read) {
		err = errNoForum
	}
	if err != nil {
		return Forum{}, err
	}
	return f, nil
}

// inForum fills what the viewer can do in the channel of a thread. The channel alone says who can read the thread, so a person who left the group cannot open their own questions there. A thread that is not in a channel stays as it is.
func (s *Service) inForum(ctx context.Context, v access.Viewer, t *thread) error {
	if t.Channel == 0 {
		return nil
	}
	f, err := s.Forum(ctx, v, t.Channel)
	if errs.KindOf(err) == errs.NotFound && err != nil || err == nil && t.ID <= f.floor() {
		return errGone
	}
	if err != nil {
		return err
	}
	t.forum, t.Audience = &f, f.Audience
	return nil
}

// may returns nil for a thread that is not in a channel, and for comments that everybody who reads them can answer.
func (t thread) may() *May {
	if t.quiet {
		return &May{}
	}
	if t.forum == nil {
		return nil
	}
	r := t.forum.Rights
	return &May{Answer: r.Write && !t.Closed && !t.Hidden && t.Deleted.IsZero(), Edit: r.Write, Delete: r.Delete, Close: r.Close && t.Deleted.IsZero()}
}

// tends says that the viewer looks after the channel of the thread.
func (t thread) tends() bool { return t.forum != nil && t.forum.Rights.Delete }

// silent returns an error for a viewer who can only read the channel of the thread.
func (t thread) silent() error {
	if t.quiet || t.forum != nil && !t.forum.Rights.Write {
		return errSilent
	}
	return nil
}

// forumPage is the page of List for Query.Channel.
func (s *Service) forumPage(ctx context.Context, v access.Viewer, q Query) (List, error) {
	f, err := s.Forum(ctx, v, q.Channel)
	if err != nil {
		return List{}, err
	}
	hidden, err := s.unseen(ctx, v, &f)
	if err != nil {
		return List{}, err
	}
	where, args := "t.channel <> 0 AND t.channel = ? AND t.id > ? AND t.active < ? AND t.deleted = 0 AND (t.hidden = 0 OR t.author = ?) AND NOT (t.author {{in ids}})", []any{q.Channel, f.floor(), q.Before, v.User, db.List(hidden)}
	if q.By != 0 {
		where, args = where+" AND t.author = ?", append(args, q.By)
	}
	if q.About != nil {
		where, args = where+" AND t.about <> '' AND t.about {{in texts}}", append(args, db.List(words(q.About)))
	}
	if q.Open {
		where += " AND t.kind = 'question' AND t.marked = 0 AND t.closed = 0"
	}
	var list []thread
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE "+where+" ORDER BY t.active DESC LIMIT ?", append(args, pageSize+1)...)
		return err
	})
	if err != nil {
		return List{}, err
	}
	for i := range list {
		list[i].forum = &f
	}
	list, next := cut(list)
	out, err := s.threads(ctx, v, list)
	return List{out, next}, err
}

// CloseThread closes a thread of a channel, or opens it again. The answers that are there stay, and nobody can write a new one.
func (s *Service) CloseThread(ctx context.Context, v access.Viewer, thread id.ID, closed bool) error {
	t, err := s.place(ctx, v, thread)
	switch {
	case err != nil:
		return err
	case !t.Deleted.IsZero():
		return errGone
	case t.forum == nil || !t.forum.Rights.Close:
		return errNoClose
	case t.Closed == closed:
		return nil
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("UPDATE discuss_thread SET closed = ? WHERE id = ?", closed, t.ID)
		return err
	})
}

const shiftKind = "forum.shifted"

// shiftStep is the number of texts that one step takes after a channel was opened, closed or deleted.
const shiftStep = 200

// shift is the data of the event forum.shifted: where the next step starts. The comments come first, because the ones of a deleted channel need the row of their thread.
type shift struct {
	After   id.ID `json:"after,omitzero"`
	Threads bool  `json:"threads,omitzero"`
}

// Shift says who can read the threads of a channel from now on. The feature that has the channels calls it in the transaction that opens, closes or deletes one. With the empty audience, the channel is deleted: nobody can read it from this moment, and its texts go away a little later. The program needs the event bus for it.
func (s *Service) Shift(tx *db.Tx, channel id.ID, to access.Audience) error {
	n, err := tx.Exec("UPDATE discuss_thread SET aud = ?, aud_id = ? WHERE channel <> 0 AND channel = ?", to.Level, to.Space, channel)
	if err != nil || n == 0 {
		return err
	}
	return s.shifted(tx, channel, shift{})
}

func (s *Service) shifted(tx *db.Tx, channel id.ID, next shift) error {
	return event.Append(tx, event.Event{Kind: shiftKind, Object: ref.Of(ref.Channel, channel), At: s.now()}, next)
}

// follow takes one step after a shift. It deletes the texts of a deleted channel. For another one, it writes an event for each text, because other features keep a copy of the audience. The row says which of the two it is, so an old event does no harm.
func (s *Service) follow(ctx context.Context, e event.Event) error {
	from, err := e.Decode[shift]()
	channel, ok := e.Object.ID()
	if err != nil || !ok {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		const in = "SELECT t.id FROM discuss_thread t WHERE t.channel <> 0 AND t.channel = ?"
		if from.Threads {
			list, err := tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.channel <> 0 AND t.channel = ? AND t.id > ? ORDER BY t.id LIMIT ?", channel, from.After, shiftStep)
			if err != nil || len(list) == 0 {
				return err
			}
			if err := s.passThreads(tx, list); err != nil {
				return err
			}
			return s.shifted(tx, channel, shift{After: list[len(list)-1].ID, Threads: true})
		}
		list, err := tx.All[comment]("SELECT "+comments+" FROM discuss_comment c WHERE c.thread IN ("+in+") AND c.id > ? ORDER BY c.id LIMIT ?", channel, from.After, shiftStep)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return s.shifted(tx, channel, shift{Threads: true})
		}
		if err := s.passComments(tx, list); err != nil {
			return err
		}
		return s.shifted(tx, channel, shift{After: list[len(list)-1].ID})
	})
}

// passComments does the work of follow for some comments.
func (s *Service) passComments(tx *db.Tx, list []comment) error {
	var in []id.ID
	for _, c := range list {
		in = append(in, c.Thread)
	}
	rows, err := tx.All[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.id {{in ids}}", db.List(in))
	if err != nil {
		return err
	}
	of := map[id.ID]thread{}
	for _, t := range rows {
		of[t.ID] = t
	}
	var gone []id.ID
	for _, c := range list {
		t := of[c.Thread]
		dead := t.Audience == access.Audience{}
		if dead {
			gone = append(gone, c.ID)
		}
		switch {
		case !c.Deleted.IsZero():
		case dead:
			err = s.said(tx, "comment.deleted", 0, t, c, Details{})
		default:
			_, d := s.render(c.Body)
			err = s.said(tx, "comment.edited", 0, t, c, Details{}, d)
		}
		if err != nil {
			return err
		}
	}
	return drop(tx, gone, "DELETE FROM discuss_comment WHERE id {{in ids}}")
}

// passThreads does the work of follow for some threads. Their comments had their turn before.
func (s *Service) passThreads(tx *db.Tx, list []thread) (err error) {
	var gone []id.ID
	for _, t := range list {
		dead := t.Audience == access.Audience{}
		if dead {
			gone = append(gone, t.ID)
		}
		switch {
		case !t.Deleted.IsZero():
		case dead:
			err = s.asked(tx, "thread.deleted", 0, t, Details{})
		default:
			_, body := s.render(t.Body)
			_, tried := s.render(t.Tried)
			err = s.asked(tx, "thread.edited", 0, t, Details{}, body, tried)
		}
		if err != nil {
			return err
		}
	}
	return drop(tx, gone, "DELETE FROM discuss_near WHERE thread {{in ids}}", "DELETE FROM discuss_comment WHERE thread {{in ids}}", "DELETE FROM discuss_thread WHERE id {{in ids}}")
}

// drop deletes texts with all their old versions.
func drop(tx *db.Tx, list []id.ID, more ...string) error {
	if len(list) == 0 {
		return nil
	}
	for _, q := range append(slices.Clip(more), "DELETE FROM discuss_version WHERE thing {{in ids}}") {
		if _, err := tx.Exec(q, db.List(list)); err != nil {
			return err
		}
	}
	return nil
}

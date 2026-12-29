package chat

import (
	"context"
	"math"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// MaxMoved is the number of messages that one move takes to another topic. A new name for a whole topic has no limit, because no message changes.
const MaxMoved = 1000

// ChangeKind is the kind of the signal about a message or a topic that changed. Its data is a Signal. Without a message, the topic has another name, another state or other messages.
const ChangeKind = "chat.change"

var (
	errNotYours = errs.New(errs.Denied, "only the author can change this message")
	errStale    = errs.New(errs.Conflict, "the message changed after you opened it. Look at the new text and try again")
	errNoDelete = errs.New(errs.Denied, "you cannot delete this message")
	errNoMove   = errs.New(errs.Denied, "you cannot move this message")
	errNoSettle = errs.New(errs.Denied, "only the person who started the topic can do this, or a person with the right for it")
	errNoTopics = errs.New(errs.Invalid, "a conversation has no topics")
	errSame     = errs.Field("name", "the messages are in this topic already")
)

// Edit is a new text for a message. Version is the version that the author changed. When the message has another one now, the edit changes nothing.
type Edit struct {
	Text    string `json:"text"`
	Version int    `json:"version"`
}

// load returns a message that the viewer can see, with its space.
func (s *Service) load(ctx context.Context, v access.Viewer, x id.ID) (p Place, m messageRow, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		m, err = message(tx, x)
		return err
	})
	if err == nil {
		p, err = s.place(ctx, v, m.Space)
	}
	if err == nil && m.ID <= p.floor() || errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return p, m, err
}

func message(tx *db.Tx, x id.ID) (messageRow, error) {
	m, err := tx.One[messageRow]("SELECT "+messageColumns+" FROM chat_message m WHERE m.id = ? AND m.deleted = 0", x)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return m, err
}

// writes says whether the viewer may change something now. A person who only deletes does not need it.
func (s *Service) writes(ctx context.Context, v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if s.opt.MayWrite == nil {
		return nil
	}
	return s.opt.MayWrite(ctx, v)
}

// Edit gives a message a new text. The old one stays in its history, and each person who can read the message can read it.
func (s *Service) Edit(ctx context.Context, v access.Viewer, x id.ID, e Edit) (Message, error) {
	if err := s.writes(ctx, v); err != nil {
		return Message{}, err
	}
	p, m, err := s.load(ctx, v, x)
	if err != nil {
		return Message{}, err
	}
	if m.Author != v.User {
		return Message{}, errNotYours
	}
	if !p.Rights.Write {
		return Message{}, p.silent()
	}
	text, html, parsed, err := s.clean(e.Text)
	if err != nil {
		return Message{}, err
	}
	if text == m.Body {
		return s.show(ctx, v, p, m)
	}
	if e.Version != m.Version {
		return Message{}, errStale
	}
	mentions, err := s.mentions(ctx, v.User, parsed)
	if err != nil {
		return Message{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Message{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := hold(tx, p); err != nil {
			return err
		}
		if m, err = message(tx, x); err != nil {
			return err
		}
		if m.Version != e.Version {
			return errStale
		}
		since := m.Edited
		if since.IsZero() {
			since = m.ID.Time()
		}
		if _, err := tx.Exec("INSERT INTO chat_version (message, n, body, html, html_v, at) VALUES (?, ?, ?, ?, ?, ?)", m.ID, m.Version, m.Body, m.HTML, m.HTMLVersion, since); err != nil {
			return err
		}
		m.Body, m.HTML, m.HTMLVersion, m.Edited = text, html, doc.Version, s.now()
		m.Version++
		if _, err := tx.Exec("UPDATE chat_message SET body = ?, html = ?, html_v = ?, version = ?, edited = ? WHERE id = ?", m.Body, m.HTML, m.HTMLVersion, m.Version, m.Edited, m.ID); err != nil {
			return err
		}
		t, err := topicOf(tx, m.Topic)
		if err != nil {
			return err
		}
		ev := event.Event{Kind: "message.edited", Actor: v.User, Object: ref.Of(ref.Message, m.ID), Author: m.Author, Audience: p.Audience, At: m.Edited, About: about(parsed, t.About)}
		if err := event.Append(tx, ev, Details{Space: p.ID, Topic: m.Topic, Reply: m.Reply, Mentions: mentions}); err != nil {
			return err
		}
		return changed(tx, p, m.Topic, m.ID)
	})
	if err != nil {
		return Message{}, err
	}
	return s.show(ctx, v, p, m)
}

// changed tells the open pages about a message, or about a whole topic when the message is zero.
func changed(tx *db.Tx, p Place, topic, x id.ID) error {
	return signal(tx, p, ChangeKind, Signal{p.ID, topic, x})
}

// Version is one text of a message.
type Version struct {
	N    int       `json:"n"`
	Text string    `json:"text"`
	HTML string    `json:"html"`
	At   time.Time `json:"at"`
}

// Versions returns all texts of a message, the first one first.
func (s *Service) Versions(ctx context.Context, v access.Viewer, x id.ID) (list []Version, err error) {
	m, err := s.Get(ctx, v, x)
	if err != nil {
		return nil, err
	}
	if !m.There() {
		return nil, errGone
	}
	type old struct {
		N           int
		Body        string
		HTML        string
		HTMLVersion int `db:"html_v"`
		At          time.Time
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list = nil
		for o, err := range tx.Rows[old]("SELECT n, body, html, html_v, at FROM chat_version WHERE message = ? AND n < ? ORDER BY n", x, m.Version) {
			if err != nil {
				return err
			}
			list = append(list, Version{o.N, o.Body, s.fresh(o.Body, o.HTML, o.HTMLVersion), o.At})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	at := m.Edited
	if at.IsZero() {
		at = m.At
	}
	return append(list, Version{m.Version, m.Text, m.HTML, at}), nil
}

// FinishVersions fills the references in the texts for the viewer of the context, as Finish does.
func (s *Service) FinishVersions(ctx context.Context, view doc.View, list []Version) error {
	texts := make([]*string, len(list))
	for i := range list {
		texts[i] = &list[i].HTML
	}
	return doc.Finish(ctx, s.opt.Cards, view, texts...)
}

// Delete takes a message and its history away. When somebody answered it, an empty place stays above the answer.
func (s *Service) Delete(ctx context.Context, v access.Viewer, x id.ID) error {
	if !v.SignedIn() {
		return errSignIn
	}
	p, m, err := s.load(ctx, v, x)
	if err != nil {
		return err
	}
	if m.Author != v.User && !p.Rights.Delete {
		return errNoDelete
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := hold(tx, p); err != nil {
			return err
		}
		if m, err = message(tx, x); err != nil {
			return err
		}
		return s.remove(tx, p, v.User, m)
	})
}

// remove takes a message out of its topic. The actor is zero for a moderator of the site.
func (s *Service) remove(tx *db.Tx, p Place, actor id.ID, m messageRow) error {
	if _, err := tx.Exec("DELETE FROM chat_version WHERE message = ?", m.ID); err != nil {
		return err
	}
	n, err := tx.Exec("DELETE FROM chat_message WHERE id = ? AND NOT EXISTS (SELECT 1 FROM chat_message a WHERE a.reply = chat_message.id AND a.deleted = 0)", m.ID)
	if err == nil && n == 0 {
		_, err = tx.Exec(empty+" WHERE id = ?", s.now(), m.ID)
	}
	if err != nil {
		return err
	}
	if m.Reply != 0 {
		// This was perhaps the last answer below an empty place.
		from, err := tx.All[id.ID]("DELETE FROM chat_message WHERE id = ? AND deleted > 0 AND NOT EXISTS (SELECT 1 FROM chat_message a WHERE a.reply = chat_message.id AND a.deleted = 0) RETURNING topic", m.Reply)
		if err != nil {
			return err
		}
		for _, topic := range from {
			if err := changed(tx, p, topic, m.Reply); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(recount, db.List([]id.ID{m.Topic})); err != nil {
		return err
	}
	if err := s.fewer(tx, []id.ID{m.Topic}); err != nil {
		return err
	}
	e := event.Event{Kind: "message.deleted", Actor: actor, Object: ref.Of(ref.Message, m.ID), Author: m.Author, Audience: p.Audience, At: s.now()}
	if err := event.Append(tx, e, Details{Space: p.ID, Topic: m.Topic, Reply: m.Reply}); err != nil {
		return err
	}
	return changed(tx, p, m.Topic, m.ID)
}

// Span says which messages of a topic move together.
type Span string

// The spans. Each one starts from the message that the person chose.
const (
	One   Span = "one"   // only this message
	Later Span = "later" // this one and all after it
	Whole Span = "all"   // all messages of the topic
)

// Move says where messages go: to the topic with the id, with the name or about a thing, as in a Draft.
type Move struct {
	Topic id.ID   `json:"topic,omitzero"`
	Name  string  `json:"name,omitzero"`
	About ref.Ref `json:"about,omitzero"`
	What  Span    `json:"what,omitzero"` // "one" when it is empty
}

// Moved is the data of the event topic.moved. The object of the event is the topic To.
type Moved struct {
	Space id.ID `json:"space"`
	From  id.ID `json:"from"`
	To    id.ID `json:"to"`
	Count int   `json:"count"` // the number of messages
}

// Move brings messages to another topic of the same space, and returns the chosen message in its new place. When a whole topic goes to a name that no other topic has, the topic gets this name and keeps its address. An author can move one message of their own without the right for it.
func (s *Service) Move(ctx context.Context, v access.Viewer, x id.ID, mv Move) (Message, error) {
	if err := s.writes(ctx, v); err != nil {
		return Message{}, err
	}
	switch mv.What {
	case "":
		mv.What = One
	case One, Later, Whole:
	default:
		return Message{}, errs.Field("what", "move one message, later ones too, or all of the topic")
	}
	p, m, err := s.load(ctx, v, x)
	if err != nil {
		return Message{}, err
	}
	if p.Direct() {
		return Message{}, errNoTopics
	}
	if !p.Rights.Move && (mv.What != One || m.Author != v.User || !p.Rights.Write) {
		return Message{}, errNoMove
	}
	to, err := s.target(ctx, v, p, Draft{Topic: mv.Topic, Name: mv.Name, About: mv.About})
	if err != nil {
		return Message{}, err
	}
	if to.day != "" {
		return Message{}, errs.Field("name", "choose the topic for the messages")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Message{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := hold(tx, p); err != nil {
			return err
		}
		if m, err = message(tx, x); err != nil {
			return err
		}
		old, err := topicOf(tx, m.Topic)
		if err != nil {
			return err
		}
		if mv.What == Whole && to.id == 0 {
			done, err := s.rename(tx, v, p, old, to)
			if err != nil || done {
				return err
			}
		}
		first, last, author := x, x, m.Author
		if mv.What != One {
			last = math.MaxInt64
		}
		if mv.What == Whole {
			first, author = p.floor()+1, old.Author
		}
		m.Topic, err = s.carry(tx, v, p, old, to, first, last, author)
		return err
	})
	if err != nil {
		return Message{}, err
	}
	return s.show(ctx, v, p, m)
}

func topicOf(tx *db.Tx, x id.ID) (topicRow, error) {
	t, err := tx.One[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.id = ?", x)
	if errs.KindOf(err) == errs.NotFound {
		err = errTopic
	}
	return t, err
}

// rename gives a topic another name. It returns false when the messages must move, because another topic has the name already or because the topic has messages that the person cannot see.
func (s *Service) rename(tx *db.Tx, v access.Viewer, p Place, t topicRow, to target) (bool, error) {
	below, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM chat_message WHERE topic = ? AND id <= ?)", t.ID, p.floor())
	if err != nil || below {
		return false, err
	}
	with, err := tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.space = ? AND t.mark = ? AND t.id <> ?", p.ID, to.mark, t.ID)
	if err != nil {
		return false, err
	}
	if len(with) > 0 {
		if with[0].Last != 0 {
			return false, nil
		}
		// Nobody sees the topic with this name any more, so the name is free. Old links to it lead here from now on.
		if _, err := tx.Exec("UPDATE chat_topic SET mark = ?, moved = ? WHERE id = ?", "old:"+with[0].ID.String(), t.ID, with[0].ID); err != nil {
			return false, err
		}
	}
	if t.Name == to.name && t.About == to.about && t.Day == "" {
		return true, nil
	}
	if _, err := tx.Exec("UPDATE chat_topic SET name = ?, about = ?, day = '', mark = ? WHERE id = ?", to.name, to.about, to.mark, t.ID); err != nil {
		return false, err
	}
	return true, s.turned(tx, v, p, t)
}

// turned writes the event about a topic with another name or another state.
func (s *Service) turned(tx *db.Tx, v access.Viewer, p Place, t topicRow) error {
	e := event.Event{Kind: "topic.changed", Actor: v.User, Object: ref.Of(ref.Topic, t.ID), Author: t.Author, Audience: p.Audience, At: s.now()}
	if err := event.Append(tx, e, nil); err != nil {
		return err
	}
	return changed(tx, p, t.ID, 0)
}

// carry brings the messages from first to last to another topic. A new topic belongs to the author.
func (s *Service) carry(tx *db.Tx, v access.Viewer, p Place, old topicRow, to target, first, last, author id.ID) (id.ID, error) {
	t, err := s.enter(tx, author, p, to)
	if err != nil {
		return 0, err
	}
	if t.ID == old.ID {
		return 0, errSame
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM (SELECT 1 FROM chat_message WHERE topic = ? AND id >= ? AND id <= ? LIMIT ?) x", old.ID, first, last, MaxMoved+1)
	if err != nil {
		return 0, err
	}
	if n > MaxMoved {
		return 0, errs.New(errs.Invalid, "one move takes at most %d messages. Start from a later message", MaxMoved)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{marks, []any{t.ID, old.ID, first, last, t.ID, t.ID, old.ID, t.ID, old.ID}},
		{"UPDATE chat_message SET topic = ? WHERE topic = ? AND id >= ? AND id <= ?", []any{t.ID, old.ID, first, last}},
		{recount, []any{db.List([]id.ID{old.ID, t.ID})}},
		{"UPDATE chat_topic SET moved = 0 WHERE id = ?", []any{t.ID}},
		{"UPDATE chat_topic SET moved = ? WHERE id = ? AND last = 0", []any{t.ID, old.ID}},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return 0, err
		}
	}
	e := event.Event{Kind: "topic.moved", Actor: v.User, Object: ref.Of(ref.Topic, t.ID), Author: t.Author, Audience: p.Audience, At: s.now()}
	if err := event.Append(tx, e, Moved{p.ID, old.ID, t.ID, n}); err != nil {
		return 0, err
	}
	if err := changed(tx, p, old.ID, 0); err != nil {
		return 0, err
	}
	return t.ID, changed(tx, p, t.ID, 0)
}

// marks sets how far each person read the topic that gets messages, before they move. There is only one number for a topic, so it stops before the first message that the person did not read, in both topics. Then no message is lost, and some that the person did read are new again. A person without a row reads from the moment when they joined, and the condition unread does this too.
const marks = `INSERT INTO chat_read (person, topic, last)
	SELECT x.person, CAST(? AS BIGINT), COALESCE((SELECT MIN(u.id) FROM (
		SELECT MIN(m.id) AS id FROM chat_message m WHERE m.topic = ? AND m.id >= ? AND m.id <= ? AND m.id > x.here AND m.deleted = 0 AND m.author <> x.person
		UNION ALL
		SELECT MIN(m.id) AS id FROM chat_message m WHERE m.topic = ? AND m.id > x.there AND m.deleted = 0 AND m.author <> x.person) u) - 1, x.most)
	FROM (SELECT person, MAX(CASE WHEN topic = ? THEN 0 ELSE last END) AS here, MAX(CASE WHEN topic = ? THEN 0 ELSE last END) AS there, MAX(last) AS most FROM chat_read WHERE topic = ? OR topic = ? GROUP BY person) x
	WHERE x.person > 0
	ON CONFLICT (person, topic) DO UPDATE SET last = excluded.last`

// Settle marks a topic as done, or opens it again. The person who started it can do this, and a person with the right. A done topic is still open for messages.
func (s *Service) Settle(ctx context.Context, v access.Viewer, topic id.ID, done bool) (Topic, error) {
	if err := s.writes(ctx, v); err != nil {
		return Topic{}, err
	}
	p, t, err := s.find(ctx, v, topic)
	if err != nil {
		return Topic{}, err
	}
	if p.Direct() {
		return Topic{}, errNoTopics
	}
	if !p.Rights.Resolve && (t.Author != v.User || !p.Rights.Write) {
		return Topic{}, errNoSettle
	}
	if t.Day != "" {
		return Topic{}, errs.New(errs.Invalid, "the topic of a day is for all things, so it is never done")
	}
	if done == t.Resolved.IsZero() {
		if err := s.opt.Pace.Person(v.User, 1); err != nil {
			return Topic{}, err
		}
		err = s.db.Write(ctx, func(tx *db.Tx) error {
			if err := hold(tx, p); err != nil {
				return err
			}
			t.Resolved = time.Time{}
			if done {
				t.Resolved = s.now()
			}
			if _, err := tx.Exec("UPDATE chat_topic SET resolved = ? WHERE id = ?", t.Resolved, t.ID); err != nil {
				return err
			}
			return s.turned(tx, v, p, t)
		})
		if err != nil {
			return Topic{}, err
		}
	}
	list, err := s.topics(ctx, v, p, []topicRow{t})
	if err != nil {
		return Topic{}, err
	}
	return list[0], nil
}

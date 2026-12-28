package chat

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
)

// Draft is a new message. It goes to the topic with the id, or to the one with the name, or to the one about a thing. A name and a thing start the topic when it is not there. Without all three, the message goes to the topic of the day.
type Draft struct {
	Topic id.ID   `json:"topic,omitzero"`
	Name  string  `json:"name,omitzero"`
	About ref.Ref `json:"about,omitzero"` // something in the library, as an exercise
	Reply id.ID   `json:"reply,omitzero"` // the message in the same topic that this one answers
	Text  string  `json:"text"`
	Nonce string  `json:"nonce,omitzero"` // a word that the client makes for this message. When the client sends it again, it gets the message that is already there
}

// Details is the data of the event message.created.
type Details struct {
	Space       id.ID   `json:"space"`
	Topic       id.ID   `json:"topic"`
	Reply       id.ID   `json:"reply,omitzero"`
	ReplyAuthor id.ID   `json:"reply_author,omitzero"`
	Mentions    []id.ID `json:"mentions,omitzero"`
}

// SignalKind is the kind of the signal about a new message.
const SignalKind = "chat"

// Signal is what an open page hears about a new message. The page then asks for the message.
type Signal struct {
	Channel id.ID `json:"channel"`
	Topic   id.ID `json:"topic"`
	Message id.ID `json:"message"`
}

// target says to which topic a message goes.
type target struct {
	id    id.ID
	name  string
	about ref.Ref
	day   string
	mark  string
}

// target reads the topic of a draft.
func (s *Service) target(ctx context.Context, v access.Viewer, d Draft) (t target, err error) {
	name := strings.Join(strings.Fields(strings.ToValidUTF8(d.Name, "")), " ")
	given := 0
	for _, is := range []bool{d.Topic != 0, name != "", !d.About.IsZero()} {
		if is {
			given++
		}
	}
	if given > 1 {
		return t, errs.Field("topic", "a message goes to one topic. Send its id, its name or the thing that it is about")
	}
	switch {
	case d.Topic != 0:
		return target{id: d.Topic}, nil
	case name != "":
		if utf8.RuneCountInString(name) > MaxName {
			return t, errs.Field("name", "the name of a topic has at most %d characters", MaxName)
		}
		if strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return t, errs.Field("name", "the name of a topic has only letters, numbers and signs")
		}
		return target{name: name, mark: "name:" + strings.ToLower(name)}, nil
	case !d.About.IsZero():
		if d.About.Subject() == "" {
			return t, errs.Field("about", "a topic can be about something in the library, as an exercise")
		}
		if s.opt.Cards != nil {
			cards, err := s.opt.Cards(access.With(ctx, v), []ref.Ref{d.About})
			if err != nil {
				return t, err
			}
			if _, ok := cards[d.About]; !ok {
				return t, errs.Field("about", "this thing does not exist, or you cannot see it")
			}
		}
		return target{about: d.About, mark: "about:" + d.About.String()}, nil
	}
	day := s.now().Format(time.DateOnly)
	return target{day: day, mark: "day:" + day}, nil
}

// Send writes a message.
func (s *Service) Send(ctx context.Context, v access.Viewer, space id.ID, d Draft) (Message, error) {
	if !v.SignedIn() {
		return Message{}, errSignIn
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return Message{}, err
		}
	}
	p, err := s.place(ctx, v, space)
	if err != nil {
		return Message{}, err
	}
	if !p.Rights.Write {
		return Message{}, errs.New(errs.Denied, "you cannot write in this channel")
	}
	text, html, parsed, err := s.clean(d.Text)
	if err != nil {
		return Message{}, err
	}
	if len(d.Nonce) > MaxNonce || !utf8.ValidString(d.Nonce) || strings.ContainsRune(d.Nonce, 0) {
		return Message{}, errs.Field("nonce", "the nonce is a word of at most %d bytes", MaxNonce)
	}
	m := messageRow{ID: s.opt.IDs.Next(), Space: space, Author: v.User, Reply: d.Reply, Body: text, HTML: html, HTMLVersion: doc.Version, Version: 1}
	if d.Nonce == "" {
		d.Nonce = m.ID.String()
	}
	var old []messageRow
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		old, err = sent(tx, m, d.Nonce)
		return err
	}); err != nil {
		return Message{}, err
	}
	if len(old) > 0 {
		return s.show(ctx, v, p, old[0])
	}
	to, err := s.target(ctx, v, d)
	if err != nil {
		return Message{}, err
	}
	mentions, err := s.mentions(ctx, v.User, parsed)
	if err != nil {
		return Message{}, err
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Message{}, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		// The client can send the same message two times at the same moment.
		if old, err = sent(tx, m, d.Nonce); err != nil || len(old) > 0 {
			return err
		}
		if err := hold(tx, p); err != nil {
			return err
		}
		t, err := s.enter(tx, v, p, to)
		if err != nil {
			return err
		}
		m.Topic = t.ID
		det := Details{Space: space, Topic: t.ID, Reply: m.Reply, Mentions: mentions}
		if m.Reply != 0 {
			det.ReplyAuthor, err = tx.One[id.ID]("SELECT author FROM chat_message WHERE id = ? AND topic = ? AND id > ? AND deleted = 0", m.Reply, t.ID, p.floor())
			if errs.KindOf(err) == errs.NotFound {
				err = errs.Field("reply", "the message that you answer is not in this topic")
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO chat_message (id, space, topic, author, reply, body, html, html_v, nonce, version, edited, deleted) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 0)",
			m.ID, m.Space, m.Topic, m.Author, m.Reply, m.Body, m.HTML, m.HTMLVersion, d.Nonce); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE chat_topic SET messages = messages + 1, last = CASE WHEN last < ? THEN ? ELSE last END WHERE id = ?", m.ID, m.ID, t.ID); err != nil {
			return err
		}
		e := event.Event{Kind: "message.created", Actor: v.User, Object: ref.Of(ref.Message, m.ID), Author: v.User, Audience: p.Audience, At: s.now(), About: about(parsed, t.About)}
		if err := event.Append(tx, e, det); err != nil {
			return err
		}
		return live.Send(tx, live.Signal{Space: p.Audience.Space, Kind: SignalKind, Data: Signal{space, t.ID, m.ID}})
	})
	if err != nil {
		return Message{}, err
	}
	if len(old) > 0 {
		m = old[0]
	}
	return s.show(ctx, v, p, m)
}

// about returns the references and the tags in a text, with the thing of the topic.
func about(d *doc.Doc, topic ref.Ref) []ref.Ref {
	list := d.Refs()
	for _, t := range d.Tags() {
		list = append(list, ref.Ref{Kind: ref.Tag, Key: t})
	}
	if !topic.IsZero() && !slices.Contains(list, topic) {
		list = append(list, topic)
	}
	return list
}

// sent returns the message that the author already sent with a nonce. A nonce is for one message only.
func sent(tx *db.Tx, m messageRow, nonce string) ([]messageRow, error) {
	old, err := tx.All[messageRow]("SELECT "+messageColumns+" FROM chat_message m WHERE m.author = ? AND m.nonce = ?", m.Author, nonce)
	if err == nil && len(old) > 0 && (old[0].Space != m.Space || old[0].Reply != m.Reply || old[0].Version == 1 && old[0].Body != m.Body) {
		err = errs.New(errs.Conflict, "you sent another message with this nonce")
	}
	return old, err
}

// hold checks that a space is still as the viewer saw it a moment before. When the channel was closed or deleted since then, the message must not go into it. The transactions of the database are serial, so nothing changes until the end of this one.
func hold(tx *db.Tx, p Place) error {
	is, err := tx.All[access.Audience]("SELECT aud, aud_id FROM chat_space WHERE id = ?", p.ID)
	if err != nil {
		return err
	}
	if len(is) == 0 {
		_, err = tx.Exec("INSERT INTO chat_space (id, aud, aud_id) VALUES (?, ?, ?)", p.ID, p.Audience.Level, p.Audience.Space)
		return err
	}
	if is[0] != p.Audience {
		return errs.New(errs.Conflict, "the channel changed at this moment. Try again")
	}
	return nil
}

// enter finds the topic of a message, or starts it.
func (s *Service) enter(tx *db.Tx, v access.Viewer, p Place, to target) (topicRow, error) {
	if to.id != 0 {
		t, err := tx.One[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.id = ? AND t.space = ? AND t.last > ?", to.id, p.ID, p.floor())
		if errs.KindOf(err) == errs.NotFound {
			err = errTopic
		}
		return t, err
	}
	const find = "SELECT " + topicColumns + " FROM chat_topic t WHERE t.space = ? AND t.mark = ?"
	t, err := tx.One[topicRow](find, p.ID, to.mark)
	if errs.KindOf(err) != errs.NotFound {
		return t, err
	}
	if to.day == "" && !p.Rights.Start {
		return t, errs.New(errs.Denied, "you cannot start a topic in this channel")
	}
	t = topicRow{ID: s.opt.IDs.Next(), Space: p.ID, Author: v.User, Name: to.name, About: to.about, Day: to.day}
	_, err = tx.Exec("INSERT INTO chat_topic (id, space, author, name, about, day, mark, messages, last, resolved) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, 0)", t.ID, t.Space, t.Author, t.Name, t.About, t.Day, to.mark)
	return t, err
}

// mentions returns the people in a text, without the author and without people who blocked the author. Some of them perhaps cannot read the channel.
func (s *Service) mentions(ctx context.Context, author id.ID, d *doc.Doc) (list []id.ID, err error) {
	var handles []string
	for _, r := range d.Refs() {
		if h, ok := strings.CutPrefix(r.Key, "@"); ok && r.Kind == ref.User {
			handles = append(handles, h)
		}
	}
	if len(handles) == 0 {
		return nil, nil
	}
	found, err := s.opt.People.Handles(ctx, handles)
	if err != nil {
		return nil, err
	}
	for _, h := range handles {
		person := found[h]
		if person == 0 || person == author || slices.Contains(list, person) {
			continue
		}
		blocks, err := s.opt.People.Blocks(ctx, author, person)
		if err != nil {
			return nil, err
		}
		if !blocks {
			list = append(list, person)
		}
	}
	return list, nil
}

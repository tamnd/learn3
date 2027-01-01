package chat

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Shift says who can read a space from now on. The feature that has the spaces calls it in the transaction that opens, closes or deletes one. With the empty audience, the space is deleted: nobody can read it from this moment, and its messages go away a little later.
func (s *Service) Shift(tx *db.Tx, space id.ID, to access.Audience) error {
	if _, err := tx.Exec("INSERT INTO chat_space (id, aud, aud_id) VALUES (?, ?, ?) ON CONFLICT (id) DO UPDATE SET aud = excluded.aud, aud_id = excluded.aud_id", space, to.Level, to.Space); err != nil {
		return err
	}
	if to != (access.Audience{}) {
		return nil
	}
	return event.Append(tx, event.Event{Kind: goneKind, Object: ref.Of(ref.Channel, space), At: s.now()}, nil)
}

const goneKind = "chat.gone"

// Subscribe deletes the messages of a space that was deleted.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("chat.gone", []string{goneKind}, s.clear)
}

// step is the number of messages that one transaction deletes, so nobody waits long for the writer.
const step = 1000

func (s *Service) clear(ctx context.Context, e event.Event) error {
	space, ok := e.Object.ID()
	if !ok {
		return nil
	}
	for {
		var n int64
		if err := s.db.Write(ctx, func(tx *db.Tx) (err error) {
			if _, err := tx.Exec("DELETE FROM chat_version WHERE message IN (SELECT id FROM chat_message WHERE space = ? ORDER BY id LIMIT ?)", space, step); err != nil {
				return err
			}
			n, err = tx.Exec("DELETE FROM chat_message WHERE id IN (SELECT id FROM chat_message WHERE space = ? ORDER BY id LIMIT ?)", space, step)
			if err != nil || n == step {
				return err
			}
			if err := unhook(tx, space); err != nil {
				return err
			}
			for _, q := range []string{
				"DELETE FROM chat_read WHERE topic IN (SELECT id FROM chat_topic WHERE space = ?)",
				"DELETE FROM chat_topic WHERE space = ?",
				"DELETE FROM chat_open WHERE space = ?",
			} {
				if _, err := tx.Exec(q, space); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if n < step {
			return nil
		}
	}
}

// Kinds returns the kinds of a topic and of a message.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Topic, ref.Message} }

// TopicURL is the address of the page of a topic.
func TopicURL(x id.ID) string { return "/topics/" + x.String() }

// MessageURL is the address that leads to a message in its topic.
func MessageURL(x id.ID) string { return "/messages/" + x.String() }

// Resolve returns the cards of topics and messages. A message has its first words as the title, or the section that it is about when the viewer sees it covered, and a topic whose messages all moved has the card of the one where they are now.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	ids := map[ref.Kind][]id.ID{}
	for _, r := range refs {
		if i, ok := r.ID(); ok {
			ids[r.Kind] = append(ids[r.Kind], i)
		}
	}
	out := map[ref.Ref]ref.Card{}
	if len(ids) == 0 {
		return out, nil
	}
	var topics []topicRow
	var said []messageRow
	asked := map[id.ID][]id.ID{} // the ids that lead to a topic
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		rows, err := tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.id {{in ids}}", db.List(ids[ref.Topic]))
		if err != nil {
			return err
		}
		for _, t := range rows {
			x := t.ID
			if t.Moved != 0 {
				if t, err = follow(tx, t.Moved); err != nil {
					return err
				}
			}
			if asked[t.ID] == nil {
				topics = append(topics, t)
			}
			asked[t.ID] = append(asked[t.ID], x)
		}
		said, err = tx.All[messageRow]("SELECT "+messageColumns+" FROM chat_message m WHERE m.id {{in ids}} AND m.deleted = 0", db.List(ids[ref.Message]))
		return err
	}); err != nil {
		return nil, err
	}
	places := map[id.ID]Place{}
	for _, t := range topics {
		places[t.Space] = Place{}
	}
	for _, m := range said {
		places[m.Space] = Place{}
	}
	for x := range places {
		p, err := s.place(ctx, v, x)
		if errs.KindOf(err) == errs.NotFound {
			delete(places, x)
			continue
		}
		if err != nil {
			return nil, err
		}
		places[x] = p
	}
	sees := func(space, x id.ID) bool {
		p, ok := places[space]
		return ok && x > p.floor()
	}
	topics = slices.DeleteFunc(topics, func(t topicRow) bool { return !sees(t.Space, t.Last) })
	said = slices.DeleteFunc(said, func(m messageRow) bool { return !sees(m.Space, m.ID) })
	things, err := s.things(ctx, v, topics)
	if err != nil {
		return nil, err
	}
	for _, t := range topics {
		p := places[t.Space]
		title := cmp.Or(t.Name, p.Name+", "+t.Day)
		if p.Direct() {
			title = p.Name
		} else if !t.About.IsZero() {
			title = t.About.Key
			if c, ok := things[t.About]; ok {
				title = c.Heading()
			}
		}
		for _, x := range asked[t.ID] {
			r := ref.Of(ref.Topic, x)
			out[r] = ref.Card{Ref: r, Title: title, Subtitle: p.Name, URL: TopicURL(t.ID), Author: t.Author}
		}
	}
	list := make([]id.ID, len(said))
	for i, m := range said {
		list[i] = m.ID
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	shorts, err := s.shorts(ctx, v, list, fewWords, 0, hidden)
	if err != nil {
		return nil, err
	}
	for _, m := range said {
		if x := shorts[m.ID]; !x.Hidden && !x.Removed && x.Author.ID != 0 {
			r, title := ref.Of(ref.Message, m.ID), x.Text
			if x.Covered {
				title = x.Card.Heading()
			}
			out[r] = ref.Card{Ref: r, Title: cmp.Or(title, x.Author.Name), Subtitle: called(x.Author), URL: MessageURL(m.ID), Author: m.Author}
		}
	}
	return out, nil
}

// things returns the cards of the things that topics are about.
func (s *Service) things(ctx context.Context, v access.Viewer, topics []topicRow) (map[ref.Ref]ref.Card, error) {
	var about []ref.Ref
	for _, t := range topics {
		if !t.About.IsZero() {
			about = append(about, t.About)
		}
	}
	if s.opt.Cards == nil || len(about) == 0 {
		return nil, nil
	}
	return s.opt.Cards(access.With(ctx, v), about)
}

// Export writes the messages of a person. The texts of other people are not in it.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type old struct {
		Message id.ID     `json:"-"`
		Text    string    `json:"text" db:"body"`
		At      time.Time `json:"at"`
	}
	type said struct {
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at" db:"-"`
		Channel id.ID     `json:"channel" db:"space"`
		Topic   id.ID     `json:"topic"`
		Name    string    `json:"name,omitzero"`
		About   ref.Ref   `json:"about,omitzero"`
		Day     string    `json:"day,omitzero"`
		Reply   id.ID     `json:"reply,omitzero"`
		Section ref.Ref   `json:"section,omitzero"`
		Text    string    `json:"text" db:"body"`
		Edited  time.Time `json:"edited,omitzero"`
		Before  []old     `json:"before,omitzero" db:"-"`
	}
	list := []said{}
	if err := s.db.Read(ctx, func(tx *db.Tx) error {
		texts := map[id.ID][]old{}
		for o, err := range tx.Rows[old]("SELECT v.message, v.body, v.at FROM chat_version v JOIN chat_message m ON m.id = v.message WHERE m.author = ? ORDER BY v.message, v.n", person) {
			if err != nil {
				return err
			}
			texts[o.Message] = append(texts[o.Message], o)
		}
		for m, err := range tx.Rows[said]("SELECT m.id, m.space, m.topic, t.name, t.about, t.day, m.reply, m.section, m.body, m.edited FROM chat_message m JOIN chat_topic t ON t.id = m.topic WHERE m.author = ? AND m.deleted = 0 ORDER BY m.id", person) {
			if err != nil {
				return err
			}
			m.At, m.Before = m.ID.Time(), texts[m.ID]
			list = append(list, m)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := f.JSON("messages.json", list); err != nil {
		return err
	}
	if err := s.exportHooks(ctx, person, f); err != nil {
		return err
	}
	settings := struct {
		Shown     bool    `json:"shown"`
		Uncovered []id.ID `json:"uncovered,omitzero"` // the channels where the person switched the cover off
	}{}
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		settings.Uncovered, err = tx.All[id.ID]("SELECT space FROM chat_open WHERE person = ? ORDER BY space", person)
		return err
	}); err != nil {
		return err
	}
	shown, err := s.Shown(ctx, access.Viewer{User: person})
	if err != nil || shown && len(settings.Uncovered) == 0 {
		return err
	}
	settings.Shown = shown
	return f.JSON("chat-settings.json", settings)
}

// empty takes everything of its author out of a message and leaves its place. The nonce becomes the id, because the messages without an author share this author.
const empty = "UPDATE chat_message SET author = 0, reply = 0, body = '', html = '', section = '', edited = 0, nonce = CAST(id AS TEXT), deleted = ?"

// ended finds the topics that a person started with a name and that have no message any more. The name is a text of the person too.
const ended = "SELECT id FROM chat_topic WHERE author = ? AND name <> '' AND last = 0 AND moved = 0"

// Erase deletes the messages of a person and what the person read. A message that somebody else answered leaves an empty place. A topic that the person started stays only when others have messages in it.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	topics, err := tx.All[id.ID]("SELECT DISTINCT topic FROM chat_message WHERE author = ? AND deleted = 0", person)
	if err != nil {
		return err
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"DELETE FROM chat_version WHERE message IN (SELECT id FROM chat_message WHERE author = ?)", []any{person}},
		{"DELETE FROM chat_message WHERE author = ? AND NOT EXISTS (SELECT 1 FROM chat_message a WHERE a.reply = chat_message.id AND a.author <> ? AND a.deleted = 0)", []any{person, person}},
		{empty + " WHERE author = ?", []any{s.now(), person}},
		{"DELETE FROM chat_read WHERE person = ?", []any{person}},
		{"DELETE FROM chat_away WHERE person = ?", []any{person}},
		{"DELETE FROM chat_open WHERE person = ?", []any{person}},
		{"UPDATE chat_hook SET maker = 0 WHERE maker = ?", []any{person}},
		{recount, []any{db.List(topics)}},
		{"DELETE FROM chat_message WHERE topic IN (" + ended + ")", []any{person}},
		{"DELETE FROM chat_read WHERE topic IN (" + ended + ")", []any{person}},
		{"DELETE FROM chat_topic WHERE id IN (" + ended + ")", []any{person}},
		// The messages of these topics are in another one, and old links lead there.
		{"UPDATE chat_topic SET name = '', mark = 'old:' || CAST(id AS TEXT) WHERE author = ? AND name <> '' AND moved <> 0", []any{person}},
		{"UPDATE chat_topic SET author = 0 WHERE author = ?", []any{person}},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return err
		}
	}
	return s.fewer(tx, topics)
}

// fewer tells the program about the conversations among some topics that lost messages.
func (s *Service) fewer(tx *db.Tx, topics []id.ID) error {
	if s.opt.Deleted == nil {
		return nil
	}
	rows, err := tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.id {{in ids}} AND t.mark = ?", db.List(topics), single)
	if err != nil {
		return err
	}
	for _, t := range rows {
		if err := s.opt.Deleted(tx, t.Space, t.Last); err != nil {
			return err
		}
	}
	return nil
}

// recount finds the number of messages and the newest one of some topics again. A topic without messages is in no list, and a new message with its name brings it back.
const recount = `UPDATE chat_topic SET
	messages = (SELECT COUNT(*) FROM chat_message m WHERE m.topic = chat_topic.id AND m.deleted = 0),
	last = COALESCE((SELECT MAX(m.id) FROM chat_message m WHERE m.topic = chat_topic.id AND m.deleted = 0), 0)
	WHERE id {{in ids}}`

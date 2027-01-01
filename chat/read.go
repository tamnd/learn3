package chat

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/ref"
)

// Topic is a list of messages with a name, about a thing in the library, or for one day.
type Topic struct {
	ID       id.ID     `json:"id"`
	Channel  id.ID     `json:"channel"`
	Name     string    `json:"name,omitzero"`
	About    ref.Ref   `json:"about,omitzero"`
	Card     *ref.Card `json:"card,omitzero"` // of About, when the program has cards and the viewer can see the thing
	Day      string    `json:"day,omitzero"`  // as 2027-01-31, for the messages without a topic
	Messages int       `json:"messages"`
	Unread   int       `json:"unread"` // up to MaxUnread, and one more means that there are more
	Last     *Short    `json:"last,omitzero"`
	Resolved time.Time `json:"resolved,omitzero"` // when somebody marked it as done
	Mine     bool      `json:"mine,omitzero"`     // the viewer started it
}

// Short is the beginning of a message.
type Short struct {
	ID      id.ID         `json:"id"`
	Topic   id.ID         `json:"topic,omitzero"`
	Author  access.Person `json:"author,omitzero"`
	Text    string        `json:"text,omitzero"`
	At      time.Time     `json:"at"`
	Removed bool          `json:"removed,omitzero"` // somebody deleted the message
	Hidden  bool          `json:"hidden,omitzero"`  // the viewer does not see this person, or not the messages of that time
	Held    bool          `json:"held,omitzero"`    // a moderator of the site hid the message. Only its author gets the text
	Section ref.Ref       `json:"section,omitzero"` // what the message is about
	Card    *ref.Card     `json:"card,omitzero"`    // of Section, when the viewer can see it
	Covered bool          `json:"covered,omitzero"` // the viewer did not read the section. There is no text
}

// Message is a message as one viewer sees it.
type Message struct {
	ID      id.ID         `json:"id"`
	Channel id.ID         `json:"channel"`
	Topic   id.ID         `json:"topic"`
	Author  access.Person `json:"author,omitzero"`
	Text    string        `json:"text"`
	HTML    string        `json:"html"`
	Reply   *Short        `json:"reply,omitzero"` // the message that this one answers
	At      time.Time     `json:"at"`
	Version int           `json:"version,omitzero"` // from 1
	Edited  time.Time     `json:"edited,omitzero"`
	Removed bool          `json:"removed,omitzero"` // only the place is left, because somebody answered it
	Hidden  bool          `json:"hidden,omitzero"`  // the viewer blocked or muted the author, or the author blocked the viewer. There is no text and no name
	Held    bool          `json:"held,omitzero"`    // a moderator of the site hid the message. Only its author gets the text
	Section ref.Ref       `json:"section,omitzero"` // what the message is about
	Card    *ref.Card     `json:"card,omitzero"`    // of Section, when the viewer can see it
	Covered bool          `json:"covered,omitzero"` // the viewer did not read the section. The text is there, and a page shows it only when the viewer asks for it
}

// There reports whether the viewer can read the message, and does not only see its place.
func (m Message) There() bool { return m.Version > 0 }

// TopicPage is a part of the topics of a space, the one with the newest message first.
type TopicPage struct {
	Topics []Topic
	Next   id.ID // give it to the next call. It is zero at the end
}

// Range says which messages to return. With no field, the newest ones.
type Range struct {
	Before id.ID // older than this one
	After  id.ID // newer than this one
	At     id.ID // some before this one, this one and some after it
	Only   id.ID // only this one, or nothing when it is not there any more

	// Seen says that the viewer sees the messages now, as with Read. It has no effect when there are none.
	Seen bool
}

// Talk is a part of the messages, the oldest one first.
type Talk struct {
	Place    Place
	Messages []Message
	Older    id.ID // the field Before of the next call. It is zero when there are no older messages
	Newer    id.ID // the field After of the next call. It is zero when there are no newer messages
}

// visible is the condition for the messages that have a place in a list. A deleted one has it when somebody answered it.
const visible = "m.id > ? AND (m.deleted = 0 OR EXISTS (SELECT 1 FROM chat_message a WHERE a.reply = m.id AND a.deleted = 0))"

// unread is the condition for the messages of others that the viewer did not read. The table r is chat_read, and its row can be missing. A message from before the viewer joined is never unread, also when a move put the row further back.
const unread = "m.id > COALESCE(r.last, ?) AND m.id > ? AND m.deleted = 0 AND m.held = 0 AND m.author <> ? AND NOT (m.author {{in ids}})"

func (s *Service) hidden(ctx context.Context, v access.Viewer) ([]id.ID, error) {
	if !v.SignedIn() {
		return nil, nil
	}
	return s.opt.People.Hidden(ctx, v.User)
}

// Topics returns the topics of a space. Before is the field Next of the page before.
func (s *Service) Topics(ctx context.Context, v access.Viewer, space, before id.ID) (out TopicPage, err error) {
	p, err := s.place(ctx, v, space)
	if err != nil {
		return out, err
	}
	where, args := "t.space = ? AND t.last > ?", []any{space, p.floor()}
	if before != 0 {
		where, args = where+" AND t.last < ?", append(args, before)
	}
	var rows []topicRow
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE "+where+" ORDER BY t.last DESC LIMIT ?", append(args, topicSize+1)...)
		return err
	})
	if err != nil {
		return out, err
	}
	if len(rows) > topicSize {
		rows = rows[:topicSize]
		out.Next = rows[topicSize-1].Last
	}
	out.Topics, err = s.topics(ctx, v, p, rows)
	return out, err
}

// Latest returns the topics with the newest messages in some spaces, at most n. A space that the viewer cannot see has none, and a topic is left out when the viewer cannot read its newest message.
func (s *Service) Latest(ctx context.Context, v access.Viewer, n int, spaces ...id.ID) ([]Topic, error) {
	places := map[id.ID]Place{}
	var rows []topicRow
	for _, x := range spaces {
		p, err := s.place(ctx, v, x)
		if errs.KindOf(err) == errs.NotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		places[x] = p
		if err := s.db.Read(ctx, func(tx *db.Tx) error {
			list, err := tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.space = ? AND t.last > ? ORDER BY t.last DESC LIMIT ?", x, p.floor(), 2*n)
			rows = append(rows, list...)
			return err
		}); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(rows, func(a, b topicRow) int { return cmp.Compare(b.Last, a.Last) })
	rows = rows[:min(len(rows), 2*n)]
	out := []Topic{}
	for x, p := range places {
		list, err := s.topics(ctx, v, p, slices.DeleteFunc(slices.Clone(rows), func(t topicRow) bool { return t.Space != x }))
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			if t.Last != nil && t.Last.Topic != 0 { // the viewer can read it
				out = append(out, t)
			}
		}
	}
	slices.SortFunc(out, func(a, b Topic) int { return cmp.Compare(b.Last.ID, a.Last.ID) })
	return out[:min(len(out), n)], nil
}

// Of returns the topics of some messages of one space, by their ids. A page that shows messages of the whole space has the names from here.
func (s *Service) Of(ctx context.Context, v access.Viewer, space id.ID, messages []Message) (map[id.ID]Topic, error) {
	out := map[id.ID]Topic{}
	if len(messages) == 0 {
		return out, nil
	}
	p, err := s.place(ctx, v, space)
	if err != nil {
		return nil, err
	}
	var ids []id.ID
	for _, m := range messages {
		if !slices.Contains(ids, m.Topic) {
			ids = append(ids, m.Topic)
		}
	}
	var rows []topicRow
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[topicRow]("SELECT "+topicColumns+" FROM chat_topic t WHERE t.space = ? AND t.last > ? AND t.id {{in ids}}", space, p.floor(), db.List(ids))
		return err
	}); err != nil {
		return nil, err
	}
	list, err := s.topics(ctx, v, p, rows)
	for _, t := range list {
		out[t.ID] = t
	}
	return out, err
}

// Topic returns one topic.
func (s *Service) Topic(ctx context.Context, v access.Viewer, topic id.ID) (Topic, error) {
	p, t, err := s.find(ctx, v, topic)
	if err != nil {
		return Topic{}, err
	}
	list, err := s.topics(ctx, v, p, []topicRow{t})
	if err != nil {
		return Topic{}, err
	}
	return list[0], nil
}

// follow returns a topic, or the one that got all its messages.
func follow(tx *db.Tx, x id.ID) (topicRow, error) {
	t, err := topicOf(tx, x)
	for err == nil && t.Moved != 0 {
		t, err = topicOf(tx, t.Moved)
	}
	return t, err
}

// find returns a topic that the viewer can see, with its space. The id of a topic whose messages all moved gives the one where they are now.
func (s *Service) find(ctx context.Context, v access.Viewer, topic id.ID) (p Place, t topicRow, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		t, err = follow(tx, topic)
		return err
	})
	if err == nil {
		p, err = s.place(ctx, v, t.Space)
	}
	if err == nil && t.Last <= p.floor() || errs.KindOf(err) == errs.NotFound {
		err = errTopic
	}
	return p, t, err
}

// topics makes rows of one space ready for the viewer.
func (s *Service) topics(ctx context.Context, v access.Viewer, p Place, rows []topicRow) ([]Topic, error) {
	out := make([]Topic, len(rows))
	var last []id.ID
	for i, t := range rows {
		out[i] = Topic{ID: t.ID, Channel: t.Space, Name: t.Name, About: t.About, Day: t.Day, Messages: t.Messages, Resolved: t.Resolved, Mine: v.SignedIn() && t.Author == v.User}
		last = append(last, t.Last)
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	type count struct {
		ID id.ID
		N  int
	}
	news := map[id.ID]int{}
	if p.Since != 0 && len(rows) > 0 {
		ids := make([]id.ID, len(rows))
		for i, t := range rows {
			ids[i] = t.ID
		}
		if err := s.db.Read(ctx, func(tx *db.Tx) error {
			for c, err := range tx.Rows[count]("SELECT t.id, (SELECT COUNT(*) FROM (SELECT 1 FROM chat_message m WHERE m.topic = t.id AND "+unread+" LIMIT ?) x) AS n FROM chat_topic t LEFT JOIN chat_read r ON r.topic = t.id AND r.person = ? WHERE t.id {{in ids}}",
				p.from(), p.from(), v.User, db.List(hidden), MaxUnread+1, v.User, db.List(ids)) {
				if err != nil {
					return err
				}
				news[c.ID] = c.N
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	shorts, err := s.shorts(ctx, v, last, fewWords, 0, hidden)
	if err != nil {
		return nil, err
	}
	cards, err := s.things(ctx, v, rows)
	if err != nil {
		return nil, err
	}
	for i, t := range rows {
		out[i].Unread, out[i].Last = news[t.ID], shorts[t.Last]
		if c, ok := cards[t.About]; ok {
			out[i].Card = &c
		}
	}
	return out, nil
}

// Shorts returns the beginnings of messages, each with at most n characters. It does not ask whether the viewer can see the space of a message, so the caller must know it. A message that is not there, or that is from a person whom the viewer hides, is not in the result.
func (s *Service) Shorts(ctx context.Context, v access.Viewer, n int, ids ...id.ID) (map[id.ID]Short, error) {
	hidden, err := s.opt.People.Hidden(ctx, v.User)
	if err != nil {
		return nil, err
	}
	list, err := s.shorts(ctx, v, ids, n, 0, hidden)
	if err != nil {
		return nil, err
	}
	out := map[id.ID]Short{}
	for x, m := range list {
		if !m.Hidden && !m.Removed && m.Author.ID != 0 {
			out[x] = *m
		}
	}
	return out, nil
}

// shorts returns the beginnings of messages, with at most n characters. The ones up to floor stay hidden.
func (s *Service) shorts(ctx context.Context, v access.Viewer, ids []id.ID, n int, floor id.ID, hidden []id.ID) (map[id.ID]*Short, error) {
	out := map[id.ID]*Short{}
	if len(ids) == 0 {
		return out, nil
	}
	type few struct {
		ID, Space, Topic, Author id.ID
		Body                     string
		Deleted, Held            time.Time
		Section                  ref.Ref
	}
	var rows []few
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[few]("SELECT id, space, topic, author, body, deleted, held, section FROM chat_message WHERE id {{in ids}} AND id > ?", db.List(ids), floor)
		return err
	}); err != nil {
		return nil, err
	}
	var authors []id.ID
	var parts []part
	for _, r := range rows {
		authors, parts = append(authors, r.Author), append(parts, part{r.Space, r.Author, r.Section})
	}
	persons, err := s.authors(ctx, authors)
	if err != nil {
		return nil, err
	}
	cover, err := s.veil(ctx, v, parts)
	if err != nil {
		return nil, err
	}
	for _, i := range ids {
		out[i] = &Short{ID: i, At: i.Time(), Hidden: true}
	}
	for i, r := range rows {
		if person, ok := persons[r.Author]; !ok || !r.Deleted.IsZero() {
			*out[r.ID] = Short{ID: r.ID, At: r.ID.Time(), Removed: true}
		} else if slices.Contains(hidden, r.Author) {
			continue
		} else if !r.Held.IsZero() && r.Author != v.User {
			*out[r.ID] = Short{ID: r.ID, At: r.ID.Time(), Held: true}
		} else {
			o := Short{ID: r.ID, At: r.ID.Time(), Topic: r.Topic, Author: person, Held: !r.Held.IsZero(), Section: r.Section}
			if o.Card, o.Covered = cover.over(parts[i]); !o.Covered {
				o.Text = s.words(r.Body, n)
			}
			*out[r.ID] = o
		}
	}
	return out, nil
}

// Messages returns messages of one topic.
func (s *Service) Messages(ctx context.Context, v access.Viewer, topic id.ID, r Range) (Talk, error) {
	var out Talk
	var t topicRow
	err := s.db.Snapshot(ctx, func(ctx context.Context) error {
		p, row, err := s.find(ctx, v, topic)
		if err != nil {
			return err
		}
		t = row
		out, err = s.talk(ctx, v, p, "m.topic = ?", t.ID, r)
		return err
	})
	if n := len(out.Messages); err == nil && r.Seen && n > 0 {
		err = s.saw(ctx, v, out.Place, t, out.Messages[n-1].ID)
	}
	return out, err
}

// All returns messages of a space, from all its topics.
func (s *Service) All(ctx context.Context, v access.Viewer, space id.ID, r Range) (Talk, error) {
	p, err := s.place(ctx, v, space)
	if err != nil {
		return Talk{}, err
	}
	return s.talk(ctx, v, p, "m.space = ?", space, r)
}

func (s *Service) talk(ctx context.Context, v access.Viewer, p Place, where string, of id.ID, r Range) (out Talk, err error) {
	out.Place = p
	var before, after []messageRow
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list := func(more, order string, n int, args ...any) ([]messageRow, error) {
			return tx.All[messageRow]("SELECT "+messageColumns+" FROM chat_message m WHERE "+where+" AND "+visible+more+" ORDER BY m.id"+order+" LIMIT ?", append(append([]any{of, p.floor()}, args...), n+1)...)
		}
		switch {
		case r.Only != 0:
			after, err = list(" AND m.id = ?", "", 1, r.Only)
		case r.After != 0:
			after, err = list(" AND m.id > ?", "", pageSize, r.After)
		case r.At != 0:
			if after, err = list(" AND m.id >= ?", "", pageSize/2, r.At); err == nil {
				before, err = list(" AND m.id < ?", " DESC", pageSize/2, r.At)
			}
		case r.Before != 0:
			before, err = list(" AND m.id < ?", " DESC", pageSize, r.Before)
		default:
			before, err = list("", " DESC", pageSize)
		}
		return err
	})
	if err != nil {
		return out, err
	}
	size := pageSize
	if r.At != 0 {
		size /= 2
	}
	older, newer := len(before) > size, len(after) > size
	before, after = before[:min(size, len(before))], after[:min(size, len(after))]
	slices.Reverse(before)
	rows := slices.Concat(before, after)
	if len(rows) > 0 {
		// The caller came from the other side, so there is something.
		if older || r.After != 0 && r.Only == 0 {
			out.Older = rows[0].ID
		}
		if newer || r.Before != 0 && r.After == 0 && r.At == 0 && r.Only == 0 {
			out.Newer = rows[len(rows)-1].ID
		}
	}
	out.Messages, err = s.messages(ctx, v, p, rows)
	return out, err
}

// Get returns one message.
func (s *Service) Get(ctx context.Context, v access.Viewer, x id.ID) (Message, error) {
	p, m, err := s.load(ctx, v, x)
	if err != nil {
		return Message{}, err
	}
	return s.show(ctx, v, p, m)
}

func (s *Service) show(ctx context.Context, v access.Viewer, p Place, m messageRow) (Message, error) {
	list, err := s.messages(ctx, v, p, []messageRow{m})
	if err != nil {
		return Message{}, err
	}
	return list[0], nil
}

// messages makes rows of one space ready for the viewer.
func (s *Service) messages(ctx context.Context, v access.Viewer, p Place, rows []messageRow) ([]Message, error) {
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	var authors, replies []id.ID
	var parts []part
	for _, m := range rows {
		authors, parts = append(authors, m.Author), append(parts, m.part())
		if m.Reply != 0 {
			replies = append(replies, m.Reply)
		}
	}
	slices.Sort(authors)
	persons, err := s.authors(ctx, slices.Compact(authors))
	if err != nil {
		return nil, err
	}
	shorts, err := s.shorts(ctx, v, replies, fewWords, p.floor(), hidden)
	if err != nil {
		return nil, err
	}
	cover, err := s.veil(ctx, v, parts)
	if err != nil {
		return nil, err
	}
	out := make([]Message, len(rows))
	for i, m := range rows {
		o := Message{ID: m.ID, Channel: m.Space, Topic: m.Topic, At: m.ID.Time(), Held: !m.Held.IsZero()}
		person, ok := persons[m.Author]
		switch {
		case !ok || !m.Deleted.IsZero():
			o.Removed, o.Held = true, false
		case slices.Contains(hidden, m.Author):
			o.Hidden, o.Held = true, false
		case o.Held && m.Author != v.User:
		default:
			o.Author, o.Text, o.HTML, o.Version, o.Edited, o.Reply = person, m.Body, s.fresh(m.Body, m.HTML, m.HTMLVersion), m.Version, m.Edited, shorts[m.Reply]
			o.Section = m.Section
			o.Card, o.Covered = cover.over(parts[i])
		}
		out[i] = o
	}
	return out, nil
}

// Finish fills the references in the texts for the viewer of the context. The view has the words of the page.
func (s *Service) Finish(ctx context.Context, view doc.View, list ...*Message) error {
	texts := make([]*string, len(list))
	for i, m := range list {
		texts[i] = &m.HTML
	}
	return doc.Finish(ctx, s.opt.Cards, view, texts...)
}

// Preview returns the HTML of a text that is not a message yet.
func (s *Service) Preview(ctx context.Context, view doc.View, text string) (string, error) {
	_, html, _, err := s.clean(text)
	if err != nil {
		return "", err
	}
	return html, doc.Finish(ctx, s.opt.Cards, view, &html)
}

// ReadKind is the kind of the signal to the other pages of a person who read something.
const ReadKind = "chat.read"

// FirstUnread returns the first message in a topic that the viewer did not read, or zero.
func (s *Service) FirstUnread(ctx context.Context, v access.Viewer, topic id.ID) (first id.ID, err error) {
	p, t, err := s.find(ctx, v, topic)
	if err != nil || p.Since == 0 {
		return 0, err
	}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return 0, err
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := tx.All[id.ID]("SELECT m.id FROM chat_message m LEFT JOIN chat_read r ON r.topic = m.topic AND r.person = ? WHERE m.topic = ? AND "+unread+" ORDER BY m.id LIMIT 1",
			v.User, t.ID, p.from(), p.from(), v.User, db.List(hidden))
		if len(list) > 0 {
			first = list[0]
		}
		return err
	})
	return first, err
}

// Read says that the viewer read a topic up to a message. It never goes back.
func (s *Service) Read(ctx context.Context, v access.Viewer, topic, last id.ID) error {
	p, t, err := s.find(ctx, v, topic)
	if err != nil {
		return err
	}
	return s.saw(ctx, v, p, t, last)
}

func (s *Service) saw(ctx context.Context, v access.Viewer, p Place, t topicRow, last id.ID) error {
	if p.Since == 0 {
		return nil // a person who only looks
	}
	last = min(last, t.Last)
	var seen []id.ID
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		seen, err = tx.All[id.ID]("SELECT last FROM chat_read WHERE person = ? AND topic = ?", v.User, t.ID)
		return err
	}); err != nil || len(seen) > 0 && seen[0] >= last {
		return err // most visits change nothing, and they do not need the writer
	}
	return s.reads(ctx, v, Signal{Channel: t.Space, Topic: t.ID, Message: last}, "VALUES (?, ?, ?)", v.User, t.ID, last)
}

// HasRead reports whether a person read a topic up to a message, for work that does not come from a request of the person.
func (s *Service) HasRead(ctx context.Context, person, topic, message id.ID) (yes bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		yes, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM chat_read WHERE person = ? AND topic = ? AND last >= ?)", person, topic, message)
		return err
	})
	return yes, err
}

// ReadAll says that the viewer read all topics of a space.
func (s *Service) ReadAll(ctx context.Context, v access.Viewer, space id.ID) error {
	p, err := s.place(ctx, v, space)
	if err != nil || p.Since == 0 {
		return err
	}
	return s.reads(ctx, v, Signal{Channel: space}, "SELECT CAST(? AS BIGINT), t.id, t.last FROM chat_topic t WHERE t.space = ? AND t.last > ?", v.User, space, p.from())
}

func (s *Service) reads(ctx context.Context, v access.Viewer, what Signal, from string, args ...any) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		marks, err := tx.All[Mark]("INSERT INTO chat_read (person, topic, last) "+from+" ON CONFLICT (person, topic) DO UPDATE SET last = excluded.last WHERE chat_read.last < excluded.last RETURNING topic, last", args...)
		if err != nil || len(marks) == 0 {
			return err
		}
		if s.opt.Read != nil {
			for i := range marks {
				marks[i].Space = what.Channel
			}
			if err := s.opt.Read(tx, v.User, marks); err != nil {
				return err
			}
		}
		return live.Send(tx, live.Signal{Person: v.User, Kind: ReadKind, Data: what})
	})
}

// Unread returns the number of messages that the viewer did not read in some spaces, up to MaxUnread, and one more when there are more. A space without unread messages is not in the result.
func (s *Service) Unread(ctx context.Context, v access.Viewer, spaces ...id.ID) (map[id.ID]int, error) {
	out := map[id.ID]int{}
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	for _, x := range spaces {
		p, err := s.place(ctx, v, x)
		if errs.KindOf(err) == errs.NotFound || err == nil && p.Since == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		var n int
		if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			// The second look at the newest message of the topic keeps the old topics out of the work.
			n, err = tx.One[int]("SELECT COUNT(*) FROM (SELECT 1 FROM chat_topic t LEFT JOIN chat_read r ON r.topic = t.id AND r.person = ? JOIN chat_message m ON m.topic = t.id WHERE t.space = ? AND t.last > COALESCE(r.last, ?) AND "+unread+" LIMIT ?) x",
				v.User, x, p.from(), p.from(), p.from(), v.User, db.List(hidden), MaxUnread+1)
			return err
		}); err != nil {
			return nil, err
		}
		if n > 0 {
			out[x] = n
		}
	}
	return out, nil
}

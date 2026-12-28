package direct

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
)

// Signal says which conversation changed.
type Signal struct {
	Space id.ID `json:"space"`
}

// signal tells the open pages of some people that a conversation changed.
func signal(tx *db.Tx, space id.ID, people ...id.ID) error {
	for _, p := range people {
		if err := live.Send(tx, live.Signal{Person: p, Kind: Kind, Data: Signal{space}}); err != nil {
			return err
		}
	}
	return nil
}

// Choices returns what a person can choose for SetRule.
func (s *Service) Choices() []Who {
	if s.opt.Together == nil {
		return []Who{Followed, Anybody}
	}
	return []Who{Followed, Together, Anybody}
}

// Rule returns who can write to the viewer without a request.
func (s *Service) Rule(ctx context.Context, v access.Viewer) (Who, error) {
	if !v.SignedIn() {
		return "", errSignIn
	}
	return s.rule(ctx, v.User)
}

func (s *Service) rule(ctx context.Context, person id.ID) (who Who, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		who, err = tx.One[Who]("SELECT who FROM direct_rule WHERE person = ?", person)
		return err
	})
	if errs.KindOf(err) == errs.NotFound || err == nil && !slices.Contains(s.Choices(), who) {
		return Followed, nil
	}
	return who, err
}

// SetRule keeps who can write to the viewer without a request. The conversations and the requests that are there do not change.
func (s *Service) SetRule(ctx context.Context, v access.Viewer, who Who) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if !slices.Contains(s.Choices(), who) {
		return errs.Field("who", "choose one of the answers")
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("INSERT INTO direct_rule (person, who) VALUES (?, ?) ON CONFLICT (person) DO UPDATE SET who = excluded.who", v.User, who)
		return err
	})
}

// lets reports whether a person takes messages from another one without a request.
func (s *Service) lets(ctx context.Context, person, from id.ID) (bool, error) {
	who, err := s.rule(ctx, person)
	if err != nil || who == Anybody {
		return err == nil, err
	}
	if s.opt.Follows != nil {
		list, err := s.opt.Follows(ctx, person)
		if err != nil || slices.Contains(list, from) {
			return err == nil, err
		}
	}
	if who == Together {
		return s.opt.Together(ctx, person, from)
	}
	return false, nil
}

// others returns the people without the viewer and without doubles, in order.
func others(v access.Viewer, people []id.ID) ([]id.ID, error) {
	list := slices.DeleteFunc(slices.Sorted(slices.Values(people)), func(p id.ID) bool { return p == v.User })
	list = slices.Compact(list)
	if len(list) == 0 {
		return nil, errs.Field("to", "choose a person to write to")
	}
	if len(list) >= MaxPeople {
		return nil, errs.Field("to", "a conversation has at most %d people, and you are one of them", MaxPeople)
	}
	return list, nil
}

// key returns the text that is the same for the same people.
func key(v access.Viewer, others []id.ID) string {
	all := slices.Sorted(slices.Values(append([]id.ID{v.User}, others...)))
	words := make([]string, len(all))
	for i, p := range all {
		words[i] = strconv.FormatInt(int64(p), 10)
	}
	return strings.Join(words, ",")
}

// Find returns the conversation that the viewer has with exactly these people. The error has the kind NotFound when there is none.
func (s *Service) Find(ctx context.Context, v access.Viewer, people []id.ID) (Conversation, error) {
	if !v.SignedIn() {
		return Conversation{}, errSignIn
	}
	list, err := others(v, people)
	if err != nil {
		return Conversation{}, err
	}
	var space id.ID
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		space, err = tx.One[id.ID]("SELECT id FROM direct_space WHERE people = ?", key(v, list))
		return err
	}); errs.KindOf(err) == errs.NotFound {
		return Conversation{}, errGone
	} else if err != nil {
		return Conversation{}, err
	}
	c, err := s.Get(ctx, v, space)
	if err == nil && c.Request && c.last == 0 {
		return Conversation{}, errGone
	}
	return c, err
}

// Start returns the conversation of the viewer with some people, and makes it when it is not there. Nobody hears of it before the first message. A person who does not take messages from the viewer gets it as a request.
func (s *Service) Start(ctx context.Context, v access.Viewer, people []id.ID) (Conversation, error) {
	if !v.SignedIn() {
		return Conversation{}, errSignIn
	}
	list, err := others(v, people)
	if err != nil {
		return Conversation{}, err
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return Conversation{}, err
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Conversation{}, err
	}
	persons, err := s.opt.People.People(ctx, list)
	if err != nil {
		return Conversation{}, err
	}
	in := map[id.ID]bool{v.User: true}
	for _, p := range list {
		if x, ok := persons[p]; !ok || x.Gone {
			return Conversation{}, errs.New(errs.NotFound, "this person does not exist")
		}
		blocked, err := s.opt.People.Blocks(ctx, v.User, p)
		if err != nil {
			return Conversation{}, err
		}
		if blocked {
			return Conversation{}, errs.New(errs.Denied, "you cannot write to @%s", persons[p].Handle)
		}
		if in[p], err = s.lets(ctx, p, v.User); err != nil {
			return Conversation{}, err
		}
	}
	var space id.ID
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		old, err := tx.All[id.ID]("SELECT id FROM direct_space WHERE people = ?", key(v, list))
		if err != nil {
			return err
		}
		if len(old) > 0 {
			space = old[0]
			return s.again(tx, space, v.User, in)
		}
		space, err = s.start(tx, v, list, in)
		return err
	})
	if err != nil {
		return Conversation{}, err
	}
	return s.Get(ctx, v, space)
}

// again opens a conversation that is there. A person who starts it accepts it too.
func (s *Service) again(tx *db.Tx, space, person id.ID, in map[id.ID]bool) error {
	m, err := find(tx, space, person)
	if err != nil {
		return err
	}
	if m.State != In {
		if err := s.accept(tx, space, person); err != nil {
			return err
		}
	}
	if m.Last != 0 {
		return nil
	}
	// Without a message it is as new, so the rules of today count. A refusal stays.
	for p, ok := range in {
		if ok {
			if _, err := tx.Exec("UPDATE direct_member SET state = ? WHERE space = ? AND person = ? AND state = ?", In, space, p, Asked); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) start(tx *db.Tx, v access.Viewer, list []id.ID, in map[id.ID]bool) (id.ID, error) {
	// A person who refused the viewer one time gets no request in another conversation.
	refused, err := tx.All[id.ID]("SELECT DISTINCT m.person FROM direct_member m JOIN direct_space s ON s.id = m.space WHERE s.author = ? AND m.state = ? AND m.person {{in ids}}", v.User, Refused, db.List(list))
	if err != nil {
		return 0, err
	}
	strangers := 0
	for _, p := range list {
		if !in[p] {
			strangers++
		}
	}
	if strangers > 0 {
		n, err := tx.One[int]("SELECT COUNT(*) FROM direct_space s JOIN direct_member m ON m.space = s.id WHERE s.author = ? AND s.id > ? AND m.state <> ?", v.User, id.At(s.opt.Now().Add(-day)), In)
		if err != nil {
			return 0, err
		}
		if n+strangers > s.opt.Requests {
			return 0, errs.New(errs.TooMany, "you wrote to many people who do not know you. Wait for their answers, or try again tomorrow")
		}
	}
	space := s.opt.IDs.Next()
	n, err := tx.Exec("INSERT INTO direct_space (id, people, pair, author, last) VALUES (?, ?, ?, ?, 0) ON CONFLICT DO NOTHING", space, key(v, list), len(list) == 1, v.User)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, errs.New(errs.Conflict, "the conversation changed at this moment. Try again")
	}
	for _, p := range append([]id.ID{v.User}, list...) {
		state := In
		if slices.Contains(refused, p) && !in[p] {
			state = Refused
		} else if !in[p] {
			state = Asked
		}
		if _, err := tx.Exec("INSERT INTO direct_member (space, person, state, since, seen) VALUES (?, ?, ?, ?, 0)", space, p, state, space); err != nil {
			return 0, err
		}
	}
	return space, nil
}

// Sent keeps that a person wrote a message in a conversation. It is for the transaction that writes the message, and an error must stop the message: before somebody accepts the conversation, there is one message only.
func (s *Service) Sent(tx *db.Tx, space, author, message id.ID) error {
	m, err := find(tx, space, author)
	if err != nil {
		return err
	}
	if m.State != In {
		return errGone
	}
	all, err := members(tx, space)
	if err != nil {
		return err
	}
	if len(all) < 2 {
		return errAlone
	}
	if m.Last != 0 && !slices.ContainsFunc(all, func(o Member) bool { return o.Person != author && o.State == In }) {
		return errWait
	}
	if _, err := tx.Exec("UPDATE direct_space SET last = ? WHERE id = ? AND last < ?", message, space, message); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE direct_member SET seen = ? WHERE space = ? AND person = ? AND seen < ?", message, space, author, message); err != nil {
		return err
	}
	return signal(tx, space, seers(all)...)
}

// seers returns the people who can see a conversation or its request.
func seers(all []Member) (out []id.ID) {
	for _, m := range all {
		if m.State != Refused {
			out = append(out, m.Person)
		}
	}
	return out
}

// Deleted keeps the newest message that is left after some went away, or zero. A person whose request has no message any more can write a new one.
func (s *Service) Deleted(tx *db.Tx, space, last id.ID) error {
	if n, err := tx.Exec("UPDATE direct_space SET last = ? WHERE id = ? AND last <> ?", last, space, last); err != nil || n == 0 {
		return err
	}
	all, err := members(tx, space)
	if err != nil {
		return err
	}
	return signal(tx, space, seers(all)...)
}

// Read keeps that a person read a conversation up to a message. A space that is no conversation does nothing.
func (s *Service) Read(tx *db.Tx, person, space, message id.ID) error {
	n, err := tx.Exec("UPDATE direct_member SET seen = ? WHERE space = ? AND person = ? AND seen < ?", message, space, person, message)
	if err != nil || n == 0 {
		return err
	}
	return signal(tx, space, person)
}

func (s *Service) accept(tx *db.Tx, space, person id.ID) error {
	if _, err := tx.Exec("UPDATE direct_member SET state = ? WHERE space = ? AND person = ?", In, space, person); err != nil {
		return err
	}
	all, err := members(tx, space)
	if err != nil {
		return err
	}
	if err := signal(tx, space, seers(all)...); err != nil {
		return err
	}
	return s.answered(tx, space, person)
}

// answered tells the news that a request has its answer.
func (s *Service) answered(tx *db.Tx, space, person id.ID) error {
	if s.opt.Answered == nil {
		return nil
	}
	return s.opt.Answered(tx, person, space)
}

// answer runs a change of the viewer in one conversation.
func (s *Service) answer(ctx context.Context, v access.Viewer, space id.ID, fn func(tx *db.Tx, m mine) error) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		m, err := find(tx, space, v.User)
		if err != nil {
			return err
		}
		if m.State == Refused {
			return errGone
		}
		return fn(tx, m)
	})
}

// Accept makes a request a conversation of the viewer. The others can then see that the viewer is there.
func (s *Service) Accept(ctx context.Context, v access.Viewer, space id.ID) error {
	return s.answer(ctx, v, space, func(tx *db.Tx, m mine) error {
		if m.State == In {
			return nil
		}
		return s.accept(tx, space, v.User)
	})
}

// Refuse takes a request away. The sender does not hear of it.
func (s *Service) Refuse(ctx context.Context, v access.Viewer, space id.ID) error {
	return s.answer(ctx, v, space, func(tx *db.Tx, m mine) error {
		if m.State == In {
			return errs.New(errs.Conflict, "you accepted this conversation already")
		}
		return s.refuse(tx, space, v.User)
	})
}

func (s *Service) refuse(tx *db.Tx, space, person id.ID) error {
	if _, err := tx.Exec("UPDATE direct_member SET state = ? WHERE space = ? AND person = ?", Refused, space, person); err != nil {
		return err
	}
	if err := signal(tx, space, person); err != nil {
		return err
	}
	return s.answered(tx, space, person)
}

// Leave takes the viewer out of a conversation. A conversation of two people is only deleted for the viewer: it comes back empty when somebody writes again. The messages go away for ever when nobody can see them any more.
func (s *Service) Leave(ctx context.Context, v access.Viewer, space id.ID) error {
	return s.answer(ctx, v, space, func(tx *db.Tx, m mine) error {
		if m.State == Asked {
			return s.refuse(tx, space, v.User)
		}
		if m.Pair {
			now := s.opt.IDs.Next()
			if _, err := tx.Exec("UPDATE direct_member SET since = ?, seen = ? WHERE space = ? AND person = ?", now, now, space, v.User); err != nil {
				return err
			}
			if err := signal(tx, space, v.User); err != nil {
				return err
			}
			return s.clear(tx, space)
		}
		return s.out(tx, space, v.User)
	})
}

// out takes a person out of a conversation for ever.
func (s *Service) out(tx *db.Tx, space, person id.ID) error {
	if _, err := tx.Exec("DELETE FROM direct_member WHERE space = ? AND person = ?", space, person); err != nil {
		return err
	}
	// The same people can have a new conversation now.
	if _, err := tx.Exec("UPDATE direct_space SET people = ? WHERE id = ?", strconv.FormatInt(int64(space), 10), space); err != nil {
		return err
	}
	all, err := members(tx, space)
	if err != nil {
		return err
	}
	if err := signal(tx, space, append(seers(all), person)...); err != nil {
		return err
	}
	return s.clear(tx, space)
}

// clear deletes a conversation when nobody can see something in it. It keeps the refusals.
func (s *Service) clear(tx *db.Tx, space id.ID) error {
	seen, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM direct_space s JOIN direct_member m ON m.space = s.id WHERE s.id = ? AND (m.state = ? AND (s.pair = 0 OR s.last > m.since) OR m.state = ? AND s.last > 0))", space, In, Asked)
	if err != nil || seen {
		return err
	}
	if s.opt.Gone != nil {
		if err := s.opt.Gone(tx, space); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM direct_member WHERE space = ? AND state <> ?", space, Refused); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE direct_space SET people = ?, last = 0 WHERE id = ?", strconv.FormatInt(int64(space), 10), space); err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM direct_space WHERE id = ? AND NOT EXISTS (SELECT 1 FROM direct_member WHERE space = ?)", space, space)
	return err
}

// Export writes the conversations of a person, with the people in them. The messages are not in it.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	var rows []mine
	if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[mine]("SELECT "+columns+from+"ORDER BY s.id", person)
		return err
	}); err != nil {
		return err
	}
	list, err := s.show(ctx, access.Viewer{User: person}, rows, 0)
	if err != nil {
		return err
	}
	who, err := s.rule(ctx, person)
	if err != nil {
		return err
	}
	type talk struct {
		ID     id.ID    `json:"id"`
		People []string `json:"people"`
		State  State    `json:"state"`
	}
	out := struct {
		Who           Who    `json:"who"`
		Conversations []talk `json:"conversations"`
	}{who, []talk{}}
	for i, c := range list {
		t := talk{c.ID, []string{}, rows[i].State}
		for _, p := range c.People {
			t.People = append(t.People, p.Handle)
		}
		out.Conversations = append(out.Conversations, t)
	}
	return f.JSON("conversations.json", out)
}

// Erase takes a person out of all conversations.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	in, err := tx.All[id.ID]("SELECT space FROM direct_member WHERE person = ?", person)
	if err != nil {
		return err
	}
	for _, space := range in {
		if err := s.out(tx, space, person); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE direct_space SET author = 0 WHERE author = ?", person); err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM direct_rule WHERE person = ?", person)
	return err
}

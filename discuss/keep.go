package discuss

import (
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Kinds returns the kinds of a question and of a comment.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Thread, ref.Comment} }

// Resolve returns the cards of questions and comments. A comment has the title of its question or of the thing that it is under, so the card never gives a solution away.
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
	hidden, err := s.hidden(ctx, v)
	if err != nil {
		return nil, err
	}
	type row struct {
		ID, Author id.ID
		Title      string
		Kind       Kind
		About      ref.Ref
		Place      int
		Thread     id.ID
		Channel    id.ID
	}
	const about = ", t.title, t.kind, t.about, t.place, t.id AS thread, t.channel FROM discuss_"
	filter, more := v.Where("t")
	filter = " AND t.kind IN ('question', 'discussion', 'erratum', 'proof') AND t.hidden = 0 AND NOT (t.author {{in ids}}) AND (t.channel <> 0 OR " + filter + ")"
	asked, said := []row{}, []row{}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if list := ids[ref.Thread]; list != nil {
			if asked, err = tx.All[row]("SELECT t.id, t.author"+about+"thread t WHERE t.id {{in ids}} AND t.deleted = 0"+filter, slices.Concat([]any{db.List(list), db.List(hidden)}, more)...); err != nil {
				return err
			}
		}
		if list := ids[ref.Comment]; list != nil {
			said, err = tx.All[row]("SELECT c.id, c.author"+about+"comment c JOIN discuss_thread t ON t.id = c.thread WHERE c.id {{in ids}} AND c.deleted = 0 AND c.hidden = 0 AND NOT (c.author {{in ids}}) AND (t.kind IN ('comments', 'talk') OR (t.id > 0"+filter+"))", slices.Concat([]any{db.List(list), db.List(hidden), db.List(hidden)}, more)...)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	// The program says who can see a room.
	var spots []Spot
	for _, r := range said {
		if r.Kind.Room() {
			spots = append(spots, Spot{r.About, r.Place})
		}
	}
	places, err := s.places(ctx, v, spots)
	if err != nil {
		return nil, err
	}
	said = slices.DeleteFunc(said, func(r row) bool {
		_, ok := places[Spot{r.About, r.Place}]
		return r.Kind.Room() && !ok
	})
	// And the channel says who can see its threads.
	forums := map[id.ID]Forum{}
	for _, r := range slices.Concat(asked, said) {
		if _, ok := forums[r.Channel]; ok || r.Channel == 0 {
			continue
		}
		f, err := s.Forum(ctx, v, r.Channel)
		if err != nil && errs.KindOf(err) != errs.NotFound {
			return nil, err
		}
		forums[r.Channel] = f
	}
	closed := func(r row) bool {
		f := forums[r.Channel]
		return r.Channel != 0 && (!f.Rights.Read || r.Thread <= f.floor())
	}
	asked, said = slices.DeleteFunc(asked, closed), slices.DeleteFunc(said, closed)
	var people []id.ID
	for _, r := range slices.Concat(asked, said) {
		people = append(people, r.Author)
	}
	persons, err := s.people(ctx, people)
	if err != nil {
		return nil, err
	}
	var things []ref.Ref
	for _, r := range slices.Concat(asked, said) {
		if (r.Kind == Erratum || r.Kind == Proof) && r.Title == "" {
			things = append(things, r.About)
		}
	}
	names, err := s.headings(ctx, v, things)
	if err != nil {
		return nil, err
	}
	add := func(kind ref.Kind, list []row, url func(id.ID) string) {
		for _, r := range list {
			if person, ok := persons[r.Author]; ok {
				c := ref.Card{Ref: ref.Of(kind, r.ID), Title: plain(r.Title), Subtitle: "@" + person.Handle, URL: url(r.ID), Author: r.Author, Helps: kind == ref.Comment}
				switch {
				case r.Kind.Room():
					c.Title = places[Spot{r.About, r.Place}].Title
				case c.Title == "":
					c.Title = names[r.About]
				}
				if c.Title == "" {
					c.Title = person.Name // the question was deleted
				}
				out[c.Ref] = c
			}
		}
	}
	add(ref.Thread, asked, address)
	add(ref.Comment, said, commentURL)
	return out, nil
}

// Export writes the questions, the other threads of channels, the reports of errors, the proofs, the answers, the checks, the comments and the replies of a person, with their old texts.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type old struct {
		Title string    `json:"title,omitzero"`
		Text  string    `json:"text"`
		Tried string    `json:"tried,omitzero"`
		At    time.Time `json:"at"`
	}
	type question struct {
		ID     id.ID     `json:"id"`
		At     time.Time `json:"at"`
		About  ref.Ref   `json:"about,omitzero"`
		Title  string    `json:"title"`
		Text   string    `json:"text"`
		Tried  string    `json:"tried,omitzero"`
		Marked id.ID     `json:"marked,omitzero"`
		Edited time.Time `json:"edited,omitzero"`
		Hidden bool      `json:"hidden,omitzero"` // by a moderator
		Before []old     `json:"before,omitzero"`

		Channel id.ID `json:"channel,omitzero"` // the channel of a group
		Kind    Kind  `json:"kind,omitzero"`    // discussion for a thread that is not a question
	}
	type report struct {
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at"`
		About   ref.Ref   `json:"about,omitzero"`
		Edition string    `json:"edition"`
		Lang    string    `json:"lang"`
		Quote   string    `json:"quote,omitzero"`
		Text    string    `json:"text"`
		State   State     `json:"state"`
		Issue   string    `json:"issue,omitzero"`
		Edited  time.Time `json:"edited,omitzero"`
		Hidden  bool      `json:"hidden,omitzero"` // by a moderator
		Before  []old     `json:"before,omitzero"`
	}
	type proof struct {
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at"`
		About   ref.Ref   `json:"about"`
		Attempt id.ID     `json:"attempt"`
		Text    string    `json:"text"`
		Tried   string    `json:"tried,omitzero"`
		Stage   Stage     `json:"stage"`
		Verdict Verdict   `json:"verdict,omitzero"`
		Edited  time.Time `json:"edited,omitzero"`
		Hidden  bool      `json:"hidden,omitzero"` // by a moderator
		Before  []old     `json:"before,omitzero"`
	}
	type answer struct {
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at"`
		Thread  id.ID     `json:"question,omitzero"`
		ReplyTo id.ID     `json:"reply_to,omitzero"`
		Gives   Gives     `json:"gives,omitzero"`
		Text    string    `json:"text"`
		Edited  time.Time `json:"edited,omitzero"`
		Hidden  bool      `json:"hidden,omitzero"` // by a moderator
		Before  []old     `json:"before,omitzero"`
		Check   *Check    `json:"check,omitzero"`
	}
	type note struct {
		answer
		Spot
	}
	questions, reports, proven, answers, remarks := []question{}, []report{}, []proof{}, []answer{}, []note{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		texts := map[id.ID][]old{}
		for v, err := range tx.Rows[version](versions+"WHERE v.thing IN (SELECT id FROM discuss_thread WHERE author = ? UNION ALL SELECT id FROM discuss_comment WHERE author = ?) ORDER BY v.thing, v.n", person, person) {
			if err != nil {
				return err
			}
			texts[v.Thing] = append(texts[v.Thing], old{v.Title, v.Body, v.Tried, v.At})
		}
		faults := map[id.ID]erratum{}
		for e, err := range tx.Rows[erratum](errata+"JOIN discuss_thread t ON t.id = e.thread WHERE t.author = ?", person) {
			if err != nil {
				return err
			}
			faults[e.Thread] = e
		}
		given := map[id.ID]standing{}
		for p, err := range tx.Rows[standing](proofs+"JOIN discuss_thread t ON t.id = p.thread WHERE t.author = ?", person) {
			if err != nil {
				return err
			}
			given[p.Thread] = p
		}
		wrote, err := tx.All[id.ID]("SELECT comment FROM discuss_check WHERE person = ?", person)
		if err != nil {
			return err
		}
		judged, err := judgements(tx, wrote)
		if err != nil {
			return err
		}
		for t, err := range tx.Rows[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.author = ? ORDER BY t.id", person) {
			if err != nil {
				return err
			}
			if t.Kind == Erratum {
				e := faults[t.ID]
				reports = append(reports, report{t.ID, t.ID.Time(), t.About, e.Edition, e.Lang, e.Quote, t.Body, e.State, e.Issue, t.Edited, t.Hidden, texts[t.ID]})
				continue
			}
			if t.Kind == Proof {
				p := given[t.ID]
				proven = append(proven, proof{t.ID, t.ID.Time(), t.About, p.Attempt, t.Body, t.Tried, p.Stage, p.Verdict, t.Edited, t.Hidden, texts[t.ID]})
				continue
			}
			kind := t.Kind
			if kind == Question {
				kind = ""
			}
			questions = append(questions, question{t.ID, t.ID.Time(), t.About, t.Title, t.Body, t.Tried, t.Marked, t.Edited, t.Hidden, texts[t.ID], t.Channel, kind})
		}
		rooms := map[id.ID]Spot{}
		for t, err := range tx.Rows[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.kind IN ('comments', 'talk') AND t.id IN (SELECT thread FROM discuss_comment WHERE author = ?)", person) {
			if err != nil {
				return err
			}
			rooms[t.ID] = Spot{t.About, t.Place}
		}
		for c, err := range tx.Rows[comment]("SELECT "+comments+" FROM discuss_comment c WHERE c.author = ? ORDER BY c.id", person) {
			if err != nil {
				return err
			}
			a := answer{c.ID, c.ID.Time(), c.Thread, c.ReplyTo, c.Gives, c.Body, c.Edited, c.Hidden, texts[c.ID], nil}
			if j, ok := judged[c.ID]; ok {
				a.Check = s.shown(j, false)
				for i := range a.Check.Remarks {
					a.Check.Remarks[i].HTML = ""
				}
			}
			if spot, ok := rooms[c.Thread]; ok {
				a.Thread = 0
				remarks = append(remarks, note{a, spot})
			} else {
				answers = append(answers, a)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := f.JSON("questions.json", questions); err != nil {
		return err
	}
	if err := f.JSON("errors.json", reports); err != nil {
		return err
	}
	if err := f.JSON("proofs.json", proven); err != nil {
		return err
	}
	if err := f.JSON("answers.json", answers); err != nil {
		return err
	}
	return f.JSON("comments.json", remarks)
}

// Erase deletes the questions, the answers and the replies of a person. A question that somebody answered, and an answer with replies, leave an empty place.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	list, err := tx.All[id.ID]("SELECT id FROM discuss_thread WHERE author = ? UNION SELECT thread FROM discuss_comment WHERE author = ?", person, person)
	if err != nil || len(list) == 0 {
		return err
	}
	if _, err := tx.Exec("DELETE FROM discuss_version WHERE thing IN (SELECT id FROM discuss_thread WHERE author = ? UNION ALL SELECT id FROM discuss_comment WHERE author = ?)", person, person); err != nil {
		return err
	}
	if _, err := tx.Exec(noErratum+" WHERE thread IN (SELECT id FROM discuss_thread WHERE author = ?)", person); err != nil {
		return err
	}
	for _, q := range []string{
		noStanding + "IN (SELECT id FROM discuss_thread WHERE author = ?)",
		"DELETE FROM discuss_remark WHERE comment IN (SELECT comment FROM discuss_check WHERE person = ?)",
		"DELETE FROM discuss_check WHERE person = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	for _, q := range []string{noThread, noComment} {
		if _, err := tx.Exec(q+" WHERE author = ?", s.now(), person); err != nil {
			return err
		}
	}
	if err := sweep(tx, list...); err != nil {
		return err
	}
	for _, x := range list {
		if err := s.settle(tx, x); err != nil {
			return err
		}
	}
	return nil
}

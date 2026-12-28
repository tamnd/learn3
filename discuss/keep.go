package discuss

import (
	"context"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Kinds returns the kinds of a question and of a comment.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Thread, ref.Comment} }

// Resolve returns the cards of questions and comments. A comment has the title of its question, so the card never gives a solution away.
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
	}
	filter, more := v.Where("t")
	filter = " AND t.hidden = 0 AND NOT (t.author {{in ids}}) AND " + filter
	asked, said := []row{}, []row{}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if list := ids[ref.Thread]; list != nil {
			if asked, err = tx.All[row]("SELECT t.id, t.author, t.title FROM discuss_thread t WHERE t.id {{in ids}} AND t.deleted = 0"+filter, slices.Concat([]any{db.List(list), db.List(hidden)}, more)...); err != nil {
				return err
			}
		}
		if list := ids[ref.Comment]; list != nil {
			said, err = tx.All[row]("SELECT c.id, c.author, t.title FROM discuss_comment c JOIN discuss_thread t ON t.id = c.thread WHERE c.id {{in ids}} AND c.deleted = 0 AND c.hidden = 0 AND NOT (c.author {{in ids}})"+filter, slices.Concat([]any{db.List(list), db.List(hidden), db.List(hidden)}, more)...)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	var people []id.ID
	for _, r := range slices.Concat(asked, said) {
		people = append(people, r.Author)
	}
	persons, err := s.people(ctx, people)
	if err != nil {
		return nil, err
	}
	add := func(kind ref.Kind, list []row, url func(id.ID) string) {
		for _, r := range list {
			if person, ok := persons[r.Author]; ok {
				c := ref.Card{Ref: ref.Of(kind, r.ID), Title: plain(r.Title), Subtitle: "@" + person.Handle, URL: url(r.ID), Author: r.Author, Helps: kind == ref.Comment}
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

// Export writes the questions, the answers and the replies of a person, with their old texts.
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
	}
	type answer struct {
		ID      id.ID     `json:"id"`
		At      time.Time `json:"at"`
		Thread  id.ID     `json:"question"`
		ReplyTo id.ID     `json:"reply_to,omitzero"`
		Gives   Gives     `json:"gives,omitzero"`
		Text    string    `json:"text"`
		Edited  time.Time `json:"edited,omitzero"`
		Hidden  bool      `json:"hidden,omitzero"` // by a moderator
		Before  []old     `json:"before,omitzero"`
	}
	questions, answers := []question{}, []answer{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		texts := map[id.ID][]old{}
		for v, err := range tx.Rows[version](versions+"WHERE v.thing IN (SELECT id FROM discuss_thread WHERE author = ? UNION ALL SELECT id FROM discuss_comment WHERE author = ?) ORDER BY v.thing, v.n", person, person) {
			if err != nil {
				return err
			}
			texts[v.Thing] = append(texts[v.Thing], old{v.Title, v.Body, v.Tried, v.At})
		}
		for t, err := range tx.Rows[thread]("SELECT "+threads+" FROM discuss_thread t WHERE t.author = ? ORDER BY t.id", person) {
			if err != nil {
				return err
			}
			questions = append(questions, question{t.ID, t.ID.Time(), t.About, t.Title, t.Body, t.Tried, t.Marked, t.Edited, t.Hidden, texts[t.ID]})
		}
		for c, err := range tx.Rows[comment]("SELECT "+comments+" FROM discuss_comment c WHERE c.author = ? ORDER BY c.id", person) {
			if err != nil {
				return err
			}
			answers = append(answers, answer{c.ID, c.ID.Time(), c.Thread, c.ReplyTo, c.Gives, c.Body, c.Edited, c.Hidden, texts[c.ID]})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := f.JSON("questions.json", questions); err != nil {
		return err
	}
	return f.JSON("answers.json", answers)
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
	for _, q := range []string{noThread, noComment} {
		if _, err := tx.Exec(q+" WHERE author = ?", s.now(), person); err != nil {
			return err
		}
	}
	return sweep(tx, list...)
}

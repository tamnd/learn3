package discuss

import (
	"context"
	"slices"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// mostNear is the largest number of concepts of one question. A text with the names of many concepts must not reach everybody.
const mostNear = 20

// Subscribe keeps the concepts of the questions in step with their texts, and the texts of a channel in step with the channel.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("discuss.forum", []string{shiftKind}, s.follow)
	if s.opt.Concepts != nil {
		b.On("discuss.near", []string{"thread.created", "thread.edited"}, s.store)
	}
}

// store puts the concepts of a question in place of the ones before. The concepts of its thing are the first ones.
func (s *Service) store(ctx context.Context, e event.Event) error {
	det, err := e.Decode[Details]()
	x, ok := e.Object.ID()
	if err != nil || !ok || det.Kind != Question {
		return err
	}
	var things []ref.Ref
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		things, err = tx.All[ref.Ref]("SELECT about FROM discuss_thread WHERE id = ? AND deleted = 0 AND channel = 0 AND about <> ''", x)
		return err
	})
	if err != nil {
		return err
	}
	for _, r := range e.About {
		if !slices.Contains(things, r) {
			things = append(things, r)
		}
	}
	var list []ref.Ref
	if len(things) > 0 {
		if list, err = s.opt.Concepts(ctx, things); err != nil {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM discuss_near WHERE thread = ?", x); err != nil {
			return err
		}
		for _, c := range list[:min(len(list), mostNear)] {
			if _, err := tx.Exec("INSERT INTO discuss_near (thread, concept) SELECT id, ? FROM discuss_thread WHERE id = ? AND deleted = 0 AND channel = 0 ON CONFLICT DO NOTHING", c, x); err != nil {
				return err
			}
		}
		return nil
	})
}

// near is the condition in SQL for the open questions that a person can perhaps answer: they are about a concept that the person knows, they are in the language of the person, and the person wrote nothing there. It is empty for a person who knows no concept yet.
func (s *Service) near(ctx context.Context, v access.Viewer) (where string, args []any, err error) {
	if !v.SignedIn() {
		return "", nil, errs.New(errs.SignIn, "sign in to see the questions that you can perhaps answer")
	}
	if s.opt.Known == nil || s.opt.Concepts == nil {
		return "", nil, errs.New(errs.Off, "this site does not know what a person can answer")
	}
	known, err := s.opt.Known(ctx, v)
	if err != nil || len(known) == 0 {
		return "", nil, err
	}
	where = `t.marked = 0 AND t.author <> ?
		AND EXISTS (SELECT 1 FROM discuss_near n WHERE n.thread = t.id AND n.concept {{in texts}})
		AND NOT EXISTS (SELECT 1 FROM discuss_comment c WHERE c.thread = t.id AND c.author = ? AND c.deleted = 0)`
	args = []any{v.User, db.List(words(known)), v.User}
	if v.Lang != "" {
		where, args = where+" AND t.lang IN (?, '')", append(args, v.Lang)
	}
	return where, args, nil
}

// nearPage is the page of List for Query.Near. The oldest question waits for the longest time, so it is the first.
func (s *Service) nearPage(ctx context.Context, v access.Viewer, after id.ID) (List, error) {
	where, args, err := s.near(ctx, v)
	if err != nil || where == "" {
		return List{}, err
	}
	list, err := s.list(ctx, v, "= 'question'", where+" AND t.id > ? ORDER BY t.id LIMIT ?", append(args, after, pageSize+1)...)
	if err != nil {
		return List{}, err
	}
	var next id.ID
	if len(list) > pageSize {
		list = list[:pageSize]
		next = list[pageSize-1].ID
	}
	out, err := s.threads(ctx, v, list)
	return List{out, next}, err
}

// Offer returns one question that the viewer can perhaps answer, and that is not one of had. A question without any answer comes first, and then the oldest one. It returns nil when there is none.
func (s *Service) Offer(ctx context.Context, v access.Viewer, had []id.ID) (*Thread, error) {
	where, args, err := s.near(ctx, v)
	if err != nil || where == "" {
		return nil, err
	}
	list, err := s.list(ctx, v, "= 'question'", where+" AND NOT (t.id {{in ids}}) ORDER BY CASE WHEN t.answers = 0 THEN 0 ELSE 1 END, t.id LIMIT 1", append(args, db.List(append([]id.ID{}, had...)))...)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	out, err := s.threads(ctx, v, list)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

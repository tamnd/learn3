package path

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// PageSize is the number of paths in one part of a list.
const PageSize = 20

// List is a part of the public paths, the newest first.
type List struct {
	Paths []Path
	Next  id.ID // give it to the next call. It is zero at the end
}

// Get returns a path with its steps, and with what the viewer did.
func (s *Service) Get(ctx context.Context, v access.Viewer, path id.ID) (Path, error) {
	filter, more := v.Where("t")
	list, err := s.rows(ctx, "t.id = ? AND (t.channel > 0 OR "+filter+")", append([]any{path}, more...)...)
	if err == nil {
		list, err = s.placed(ctx, v, list)
	}
	if err != nil {
		return Path{}, err
	}
	if len(list) == 0 {
		return Path{}, errGone
	}
	a := list[0]
	if v.SignedIn() && a.Author != 0 && v.User != a.Author {
		blocks, err := s.opt.People.Blocks(ctx, v.User, a.Author)
		if err != nil {
			return Path{}, err
		}
		if blocks {
			return Path{}, errGone
		}
	}
	out, err := s.show(ctx, v, true, a)
	if err != nil {
		return Path{}, err
	}
	if len(out) == 0 {
		return Path{}, errGone
	}
	return out[0], nil
}

// Mine returns all paths of the viewer without their steps. The ones that they put away are at the end, and the others have the last change first.
func (s *Service) Mine(ctx context.Context, v access.Viewer) ([]Path, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.rows(ctx, "t.author = ? ORDER BY CASE WHEN t.away = 0 THEN 0 ELSE 1 END, t.away DESC, t.changed DESC, t.id DESC", v.User)
	if err != nil {
		return nil, err
	}
	return s.show(ctx, v, false, list...)
}

// Active returns the paths of the viewer that are not finished and not put away, with their steps.
func (s *Service) Active(ctx context.Context, v access.Viewer) ([]Path, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	list, err := s.rows(ctx, "t.author = ? AND t.away = 0 ORDER BY t.changed DESC, t.id DESC", v.User)
	if err != nil {
		return nil, err
	}
	all, err := s.show(ctx, v, true, list...)
	out := []Path{}
	for _, p := range all {
		if p.Next != nil {
			out = append(out, p)
		}
	}
	return out, err
}

// Public returns the paths that everybody can read, without their steps. Before is zero for the first part. With by, only the paths of one person are there.
func (s *Service) Public(ctx context.Context, v access.Viewer, by, before id.ID) (List, error) {
	l, hidden := List{Paths: []Path{}}, []id.ID{}
	switch {
	case !v.SignedIn() || by == v.User:
	case by != 0: // a mute hides a person in the lists, and not on their own page
		if away, err := s.opt.People.Blocks(ctx, v.User, by); err != nil || away {
			return l, err
		}
	default:
		list, err := s.opt.People.Hidden(ctx, v.User)
		if err != nil {
			return l, err
		}
		hidden = append(hidden, list...)
	}
	if before == 0 {
		before = math.MaxInt64
	}
	where, args := "t.aud = 2 AND t.id < ? AND NOT (t.author {{in ids}})", []any{before, db.List(hidden)}
	if by != 0 {
		where, args = where+" AND t.author = ?", append(args, by)
	}
	list, err := s.rows(ctx, where+" ORDER BY t.id DESC LIMIT ?", append(args, PageSize+1)...)
	if err != nil {
		return l, err
	}
	if len(list) > PageSize {
		list = list[:PageSize]
		l.Next = list[PageSize-1].ID
	}
	l.Paths, err = s.show(ctx, v, false, list...)
	return l, err
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[row]("SELECT "+columns+" FROM path_path t WHERE "+where, args...)
		return err
	})
	return list, err
}

// show makes paths from rows. A path of a person who is gone is not there. The rows of plans have their channel already.
func (s *Service) show(ctx context.Context, v access.Viewer, whole bool, list ...row) ([]Path, error) {
	authors, ids := make([]id.ID, len(list)), make([]id.ID, len(list))
	for i, a := range list {
		authors[i], ids[i] = a.Author, a.ID
	}
	people, err := s.opt.People.People(ctx, authors)
	if err != nil {
		return nil, err
	}
	type tick struct {
		Path id.ID
		Step int
	}
	ticks := map[tick]bool{}
	if v.SignedIn() {
		err := s.db.Read(ctx, func(tx *db.Tx) error {
			for t, err := range tx.Rows[tick]("SELECT path, step FROM path_tick WHERE person = ? AND path {{in ids}}", v.User, db.List(ids)) {
				if err != nil {
					return err
				}
				ticks[t] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out, from, all := make([]Path, 0, len(list)), []int{}, []Step{}
	for _, a := range list {
		author, ok := people[a.Author]
		if !ok && a.place == nil {
			continue
		}
		p, err := a.path(author)
		if err != nil {
			return nil, err
		}
		p.May = a.may(v)
		steps, err := a.steps()
		if err != nil {
			return nil, err
		}
		for i := range steps {
			steps[i].Ticked = ticks[tick{a.ID, steps[i].ID}]
		}
		out, from, all = append(out, p), append(from, len(all)), append(all, steps...)
	}
	// One question for the steps of all paths.
	if err := s.mark(ctx, v, all); err != nil {
		return nil, err
	}
	for i := range out {
		p := &out[i]
		steps := all[from[i] : from[i]+p.Size : from[i]+p.Size]
		for j, k := range steps {
			if k.Done {
				p.Done++
			} else if p.Next == nil {
				p.Next = &steps[j]
			}
		}
		if whole {
			p.Steps = steps
		}
	}
	return out, nil
}

// mark gives the steps the names that their things have now, and says which are done.
func (s *Service) mark(ctx context.Context, v access.Viewer, steps []Step) error {
	var refs []ref.Ref
	for _, k := range steps {
		if !k.Ref.IsZero() {
			refs = append(refs, k.Ref)
		}
	}
	now, err := s.opt.Current(ctx, refs...)
	if err != nil {
		return err
	}
	var open []Step
	for i := range steps {
		k := &steps[i]
		if x, ok := now[k.Ref]; ok {
			k.Ref = x
		}
		if k.Done = k.Ticked; !k.Done && k.Rule != ByHand {
			open = append(open, *k)
		}
	}
	if s.opt.Done == nil || !v.SignedIn() || len(open) == 0 {
		return nil
	}
	done, err := s.opt.Done(ctx, v, open)
	for i := range steps {
		steps[i].Done = steps[i].Done || done[steps[i].Task()]
	}
	return err
}

// Kinds returns the kind of a path.
func (s *Service) Kinds() []ref.Kind { return []ref.Kind{ref.Path} }

// URL returns the address of a path on the site.
func URL(path id.ID) string { return "/paths/" + path.String() }

// PlanURL returns the address of the page of a channel with a plan.
func PlanURL(channel id.ID) string { return "/plan/" + channel.String() }

func card(a row, handle string) ref.Card {
	if c := a.place; c != nil {
		return ref.Card{Ref: ref.Of(ref.Path, a.ID), Title: a.Title, Subtitle: c.Above.Heading(), URL: PlanURL(c.ID)}
	}
	return ref.Card{Ref: ref.Of(ref.Path, a.ID), Title: a.Title, Subtitle: "@" + handle, URL: URL(a.ID), Author: a.Author}
}

// Resolve returns the cards of paths that the viewer can read.
func (s *Service) Resolve(ctx context.Context, v access.Viewer, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
	out, ids := map[ref.Ref]ref.Card{}, []id.ID{}
	for _, r := range refs {
		if x, ok := r.ID(); ok && r.Kind == ref.Path {
			ids = append(ids, x)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	filter, more := v.Where("t")
	list, err := s.rows(ctx, "t.id {{in ids}} AND (t.channel > 0 OR "+filter+")", append([]any{db.List(ids)}, more...)...)
	if err == nil {
		list, err = s.placed(ctx, v, list)
	}
	if err != nil {
		return nil, err
	}
	authors := make([]id.ID, len(list))
	for i, a := range list {
		authors[i] = a.Author
	}
	people, err := s.opt.People.People(ctx, authors)
	for _, a := range list {
		if p, ok := people[a.Author]; ok || a.place != nil {
			c := card(a, p.Handle)
			out[c.Ref] = c
		}
	}
	return out, err
}

// find reads a path for a moderator. There is no filter for a viewer.
func find(tx *db.Tx, object ref.Ref) (row, error) {
	x, ok := object.ID()
	if !ok || object.Kind != ref.Path {
		return row{}, errGone
	}
	a, err := tx.One[row]("SELECT "+columns+" FROM path_path t WHERE t.id = ? AND (t.aud = 2 OR t.hidden = 1)", x)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return a, err
}

// Copy returns the card and the words of a public path for a report to the moderators. There is no filter for a viewer.
func (s *Service) Copy(ctx context.Context, object ref.Ref) (ref.Card, string, error) {
	var a row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		a, err = find(tx, object)
		return err
	})
	if err != nil {
		return ref.Card{}, "", err
	}
	people, err := s.opt.People.People(ctx, []id.ID{a.Author})
	if err != nil {
		return ref.Card{}, "", err
	}
	steps, err := a.steps()
	text := a.Title + "\n\n" + a.Why
	for _, k := range steps {
		if k.Note != "" {
			text += "\n- " + k.Note
		}
	}
	return card(a, people[a.Author].Handle), text, err
}

// Hide hides a path from everybody but its author, or shows it again.
func (s *Service) Hide(tx *db.Tx, object ref.Ref, hide bool) error {
	a, err := find(tx, object)
	if err != nil || a.Hidden == hide {
		return err
	}
	a.Audience = access.Everybody
	if hide {
		a.Audience = access.Audience{}
	}
	if _, err := tx.Exec("UPDATE path_path SET hidden = ?, aud = ?, aud_id = ? WHERE id = ?", hide, a.Level, a.Space, a.ID); err != nil {
		return err
	}
	return s.event(tx, "path.changed", a, a.Author)
}

// Remove deletes a public path for a moderator.
func (s *Service) Remove(tx *db.Tx, object ref.Ref) error {
	a, err := find(tx, object)
	if err != nil {
		return err
	}
	return s.remove(tx, a, a.Author)
}

// Export writes all paths of a person, each as Markdown and as JSON.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	v := access.Viewer{User: person}
	list, err := s.rows(ctx, "t.author = ? ORDER BY t.id", person)
	if err != nil {
		return err
	}
	all, err := s.show(ctx, v, true, list...)
	if err != nil {
		return err
	}
	for _, p := range all {
		if err := f.Text(p.ID.String()+".md", p.markdown()); err != nil {
			return err
		}
	}
	if err := f.JSON("paths.json", all); err != nil {
		return err
	}
	return s.exportTicks(ctx, person, f)
}

func (p Path) markdown() string {
	var b strings.Builder
	b.WriteString("# " + p.Title + "\n\n")
	if p.Why != "" {
		b.WriteString(p.Why + "\n\n")
	}
	for i, k := range p.Steps {
		mark := " "
		if k.Done {
			mark = "x"
		}
		b.WriteString(strconv.Itoa(i+1) + ". [" + mark + "]")
		if !k.Ref.IsZero() {
			b.WriteString(" [[" + k.Ref.String() + "]]")
		}
		if k.Note != "" {
			b.WriteString(" " + k.Note)
		}
		if k.Due != "" {
			b.WriteString(" (" + string(k.Due) + ")")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Erase deletes everything of a person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	list, err := tx.All[id.ID]("SELECT id FROM path_path WHERE author = ?", person)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM path_tick WHERE path {{in ids}}", db.List(list)); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM path_tick WHERE person = ?", "DELETE FROM path_path WHERE author = ?"} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

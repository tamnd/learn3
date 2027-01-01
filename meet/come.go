package meet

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

// MaxComing is how many people the list of a meeting shows.
const MaxComing = 50

// Coming says who comes to a meeting. Only the members of the group see it.
type Coming struct {
	Me     bool            `json:"me"`     // the viewer comes
	People []access.Person `json:"people"` // in the order of their names
}

// Coming returns the people who said that they come to a meeting and who are in its group now. It is empty for a viewer who is not a member.
func (s *Service) Coming(ctx context.Context, v access.Viewer, meeting id.ID) (out Coming, err error) {
	_, c, err := s.find(ctx, v, meeting)
	if err != nil {
		return out, err
	}
	out.People = []access.Person{}
	if !c.Rights.Come || s.opt.Members == nil {
		return out, nil
	}
	var said []id.ID
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		if out.Me, err = tx.One[bool]("SELECT EXISTS (SELECT 1 FROM meet_come WHERE meeting = ? AND person = ?)", meeting, v.User); err != nil {
			return err
		}
		said, err = tx.All[id.ID]("SELECT person FROM meet_come WHERE meeting = ? ORDER BY person LIMIT ?", meeting, MaxComing)
		return err
	})
	if err != nil || len(said) == 0 {
		return out, err
	}
	if out.Me && !slices.Contains(said, v.User) {
		said[len(said)-1] = v.User // a person always sees their own name
	}
	out.People, err = s.opt.Members(ctx, v, c.Group.Ref, said)
	return out, err
}

// Come says that the viewer comes to a meeting, or takes it back. It needs a member of the group and a meeting that is not over.
func (s *Service) Come(ctx context.Context, v access.Viewer, meeting id.ID, yes bool) error {
	a, c, err := s.find(ctx, v, meeting)
	if err != nil {
		return err
	}
	if !v.SignedIn() {
		return errSignIn
	}
	if !c.Rights.Come {
		return errMember
	}
	if !a.Ends.After(s.now()) {
		return errOver
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if !yes {
			_, err := tx.Exec("DELETE FROM meet_come WHERE meeting = ? AND person = ?", meeting, v.User)
			return err
		}
		if there, err := tx.One[bool]("SELECT EXISTS (SELECT 1 FROM meet_meeting WHERE id = ?)", meeting); err != nil {
			return err
		} else if !there {
			return errGone
		}
		_, err := tx.Exec("INSERT INTO meet_come (meeting, person) VALUES (?, ?) ON CONFLICT DO NOTHING", meeting, v.User)
		return err
	})
}

// uncome forgets who comes to some meetings, because they are deleted or begin at another time.
func uncome(tx *db.Tx, meetings ...id.ID) error {
	_, err := tx.Exec("DELETE FROM meet_come WHERE meeting {{in ids}}", db.List(meetings))
	return err
}

// Export writes the meetings to which a person said that they come, as far as they can still see them.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	list, err := s.rows(ctx, "id IN (SELECT meeting FROM meet_come WHERE person = ?) ORDER BY starts, id", person)
	if err != nil || len(list) == 0 {
		return err
	}
	v, err := s.opt.Viewer(ctx, person)
	if err != nil {
		return err
	}
	seen, err := s.readable(ctx, v, list)
	if err != nil {
		return err
	}
	type meeting struct {
		ID     ref.Ref   `json:"id"`
		Title  string    `json:"title"`
		Starts time.Time `json:"starts"`
	}
	out := make([]meeting, len(seen))
	for i, m := range seen {
		out[i] = meeting{ref.Of(ref.Meeting, m.ID), m.Title, m.Starts}
	}
	return f.JSON("meetings.json", out)
}

// Erase forgets to which meetings a person comes. The meetings belong to their groups and stay, and they do not say who made them. The address of a calendar goes away with the other links of the person.
func (*Service) Erase(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("DELETE FROM meet_come WHERE person = ?", person)
	return err
}

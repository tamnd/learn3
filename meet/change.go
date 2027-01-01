package meet

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Draft is a new meeting, or some of them at the same hour of each week.
type Draft struct {
	Channel id.ID     `json:"channel"`
	Title   string    `json:"title"`
	Starts  time.Time `json:"starts"`
	Zone    string    `json:"zone,omitzero"`    // UTC when it is empty
	Minutes int       `json:"minutes,omitzero"` // 60 when it is zero
	Place   string    `json:"place,omitzero"`
	Note    string    `json:"note,omitzero"`
	Weeks   int       `json:"weeks,omitzero"` // the number of meetings, one in each week. Zero is one
}

// Change is a change of one meeting. A field that is nil stays as it is.
type Change struct {
	Version int        `json:"version"` // the one that the person read
	Title   *string    `json:"title,omitempty"`
	Starts  *time.Time `json:"starts,omitempty"`
	Zone    *string    `json:"zone,omitempty"`
	Minutes *int       `json:"minutes,omitempty"`
	Place   *string    `json:"place,omitempty"`
	Note    *string    `json:"note,omitempty"`
}

// line makes one line of a text.
func line(text string) string {
	return strings.Join(strings.Fields(strings.ToValidUTF8(text, "")), " ")
}

func limit(field, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return errs.Field(field, "this text has at most %d characters, and yours has %d", most, n)
	}
	return nil
}

// clean checks the words and the hours of a meeting.
func (a *row) clean(minutes int) error {
	a.Title, a.Place = line(a.Title), line(a.Place)
	a.Note = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(a.Note, ""), "\r\n", "\n"))
	if a.Title == "" {
		return errs.Field("title", "give the meeting a title")
	}
	for _, x := range []struct {
		field, text string
		most        int
	}{{"title", a.Title, MaxTitle}, {"place", a.Place, MaxPlace}, {"note", a.Note, MaxNote}} {
		if err := limit(x.field, x.text, x.most); err != nil {
			return err
		}
	}
	if _, err := zone(a.Zone); err != nil {
		return err
	}
	if minutes < 5 || minutes > MaxMinutes {
		return errs.Field("minutes", "a meeting has 5 to %d minutes", MaxMinutes)
	}
	a.Starts = a.Starts.UTC().Truncate(time.Minute)
	a.Ends = a.Starts.Add(time.Duration(minutes) * time.Minute)
	return nil
}

// soon checks the day of a meeting. A person can still write down a meeting that began today.
func (s *Service) soon(t time.Time) error {
	if now := s.now(); t.Before(now.AddDate(0, 0, -1)) || t.After(now.AddDate(MaxYears, 0, 0)) {
		return errs.Field("starts", "a meeting starts between today and %d years from now", MaxYears)
	}
	return nil
}

// begin checks that the viewer can change the meetings of a channel now.
func (s *Service) begin(ctx context.Context, v access.Viewer, c Channel) error {
	if !v.SignedIn() {
		return errSignIn
	}
	if !c.Rights.Edit {
		return errRight
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return err
		}
	}
	return s.opt.Pace.Person(v.User, 1)
}

// Make makes the meetings of a draft and returns them, the first one first.
func (s *Service) Make(ctx context.Context, v access.Viewer, d Draft) ([]Meeting, error) {
	c, err := s.Channel(ctx, v, d.Channel)
	if err != nil {
		return nil, err
	}
	if err := s.begin(ctx, v, c); err != nil {
		return nil, err
	}
	if d.Zone == "" {
		d.Zone = "UTC"
	}
	if d.Minutes == 0 {
		d.Minutes = 60
	}
	if d.Weeks == 0 {
		d.Weeks = 1
	}
	if d.Weeks < 0 || d.Weeks > MaxWeeks {
		return nil, errs.Field("weeks", "you can make 1 to %d meetings at once", MaxWeeks)
	}
	first := row{Channel: c.ID, Audience: c.Audience, Title: d.Title, Starts: d.Starts, Zone: d.Zone, Place: d.Place, Note: d.Note, Version: 1, Changed: s.now()}
	if err := first.clean(d.Minutes); err != nil {
		return nil, err
	}
	if err := s.soon(first.Starts); err != nil {
		return nil, err
	}
	list := make([]row, d.Weeks)
	for i := range list {
		// Each meeting is at the same hour of the clock, also when the clocks of the group change in summer.
		a := first
		a.Starts = local(first.Starts, first.Zone).AddDate(0, 0, 7*i).UTC()
		a.Ends = a.Starts.Add(time.Duration(d.Minutes) * time.Minute)
		if a.ID = s.opt.IDs.Next(); d.Weeks > 1 {
			if i == 0 {
				first.Series = a.ID
			}
			a.Series = first.Series
		}
		list[i] = a
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.One[int]("SELECT COUNT(*) FROM meet_meeting WHERE channel = ? AND ends > ?", c.ID, s.now())
		if err != nil {
			return err
		}
		if n+len(list) > MaxUpcoming {
			return errs.New(errs.Conflict, "a channel has at most %d meetings that are not over", MaxUpcoming)
		}
		for _, a := range list {
			if _, err := tx.Exec("INSERT INTO meet_meeting ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", a.ID, a.Channel, a.Level, a.Space, a.Series, a.Title, a.Starts, a.Ends, a.Zone, a.Place, a.Note, a.Version, a.Changed); err != nil {
				return err
			}
			if err := s.event(tx, "meeting.made", a, v.User); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.settle(ctx, v, c, list); err != nil {
		return nil, err
	}
	return all(list, c), nil
}

// settle repairs meetings that were made while their channel changed. Shift finds only the ones that are stored already, so the service asks for the channel again after it stored new ones. When the viewer cannot see the channel any more, the new meetings go away and the others stay.
func (s *Service) settle(ctx context.Context, v access.Viewer, c Channel, list []row) error {
	now, err := s.Channel(ctx, v, c.ID)
	gone := errs.KindOf(err) == errs.NotFound
	if err != nil && !gone || err == nil && now.Audience == c.Audience {
		return err
	}
	if !gone {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.Shift(tx, c.ID, now.Audience) })
	}
	made := make([]id.ID, len(list))
	for i, a := range list {
		made[i] = a.ID
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.Exec("DELETE FROM meet_meeting WHERE id {{in ids}}", db.List(made))
		return err
	})
	if err != nil {
		return err
	}
	return errNoChannel
}

func (s *Service) event(tx *db.Tx, kind string, a row, actor id.ID) error {
	return event.Append(tx, event.Event{Kind: kind, Actor: actor, Object: ref.Of(ref.Meeting, a.ID), About: []ref.Ref{ref.Of(ref.Channel, a.Channel)}, Audience: a.Audience, At: s.now()}, nil)
}

// Change changes one meeting. The other meetings of its series stay as they are. When it begins at another time, each person must say again that they come.
func (s *Service) Change(ctx context.Context, v access.Viewer, meeting id.ID, x Change) (Meeting, error) {
	_, c, err := s.find(ctx, v, meeting)
	if err != nil {
		return Meeting{}, err
	}
	if err := s.begin(ctx, v, c); err != nil {
		return Meeting{}, err
	}
	var a row
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if a, err = tx.One[row]("SELECT "+columns+" FROM meet_meeting WHERE id = ?", meeting); errs.KindOf(err) == errs.NotFound {
			return errGone
		} else if err != nil {
			return err
		}
		if a.Version != x.Version {
			return errOther
		}
		minutes, before := int(a.Ends.Sub(a.Starts)/time.Minute), a.Starts
		set(&a.Title, x.Title)
		set(&a.Starts, x.Starts)
		set(&a.Zone, x.Zone)
		set(&minutes, x.Minutes)
		set(&a.Place, x.Place)
		set(&a.Note, x.Note)
		if err := a.clean(minutes); err != nil {
			return err
		}
		if !a.Starts.Equal(before) {
			if err := s.soon(a.Starts); err != nil {
				return err
			}
		}
		if !a.Starts.Equal(before) { // nobody said yet that they come at this time
			if err := uncome(tx, a.ID); err != nil {
				return err
			}
		}
		a.Version, a.Changed = a.Version+1, s.now()
		if _, err := tx.Exec("UPDATE meet_meeting SET title = ?, starts = ?, ends = ?, zone = ?, place = ?, note = ?, version = ?, changed = ? WHERE id = ?", a.Title, a.Starts, a.Ends, a.Zone, a.Place, a.Note, a.Version, a.Changed, a.ID); err != nil {
			return err
		}
		return s.event(tx, "meeting.changed", a, v.User)
	})
	return a.show(c), err
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// Delete deletes a meeting. With later, the meetings of its series that come after it go away too.
func (s *Service) Delete(ctx context.Context, v access.Viewer, meeting id.ID, later bool) error {
	a, c, err := s.find(ctx, v, meeting)
	if err != nil {
		return err
	}
	if err := s.begin(ctx, v, c); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		where, args := "id = ?", []any{a.ID}
		if later && a.Series != 0 {
			where, args = "channel = ? AND series = ? AND starts >= ?", []any{a.Channel, a.Series, a.Starts}
		}
		list, err := tx.All[row]("DELETE FROM meet_meeting WHERE "+where+" RETURNING "+columns, args...)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errGone
		}
		gone := make([]id.ID, len(list))
		for i, a := range list {
			gone[i] = a.ID
			if err := s.event(tx, "meeting.deleted", a, v.User); err != nil {
				return err
			}
		}
		return uncome(tx, gone...)
	})
}

// Shift says who can read the meetings of a channel from now on. The feature that has the channels calls it in the transaction that opens, closes or deletes one. With the empty audience, the channel is deleted, and its meetings too.
func (s *Service) Shift(tx *db.Tx, channel id.ID, to access.Audience) error {
	if to == (access.Audience{}) {
		if _, err := tx.Exec("DELETE FROM meet_come WHERE meeting IN (SELECT id FROM meet_meeting WHERE channel = ?)", channel); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM meet_meeting WHERE channel = ?", channel)
		return err
	}
	_, err := tx.Exec("UPDATE meet_meeting SET aud = ?, aud_id = ? WHERE channel = ?", to.Level, to.Space, channel)
	return err
}

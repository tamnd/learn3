package notify

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Mail says when the things of a topic go into a letter.
type Mail string

// The ways to send a topic.
const (
	NoMail Mail = "off"
	Digest Mail = "digest" // in one letter with all others
	Soon   Mail = "soon"   // in some minutes, but not in the quiet hours
)

// Letters says how often a person gets a digest.
type Letters string

// The digests.
const (
	Never   Letters = "off" // no letters about notifications, also none for a topic with Soon
	EachDay Letters = "day"
	Weekly  Letters = "week" // on Monday
)

// Channel says where the things of one topic go.
type Channel struct {
	Page bool `json:"page"` // in the list on the site
	Mail Mail `json:"mail"`
	Push bool `json:"push"` // to the devices of the person
}

// Settings is what a person chose.
type Settings struct {
	Topics    map[Topic]Channel `json:"topics"`
	Letters   Letters           `json:"letters"`
	QuietFrom int               `json:"quiet_from"` // the hour from which no letter and no push message goes out, in the time of the person
	QuietTo   int               `json:"quiet_to"`   // the hour at which the digest goes out. When it is the same as QuietFrom, no hour is quiet
	Zone      string            `json:"zone,omitzero"`

	Week     bool   `json:"week"`     // a letter on Sunday about what the person learned
	Reminder string `json:"reminder"` // the time of the day for the reminder to learn, as "19:00", or empty for none
}

// Change has the settings to change. A nil field, or a topic that is absent, stays as it is.
type Change struct {
	Topics    map[Topic]Channel `json:"topics,omitempty"`
	Letters   *Letters          `json:"letters,omitempty"`
	QuietFrom *int              `json:"quiet_from,omitempty"`
	QuietTo   *int              `json:"quiet_to,omitempty"`
	Zone      *string           `json:"zone,omitempty"`
	Week      *bool             `json:"week,omitempty"`
	Reminder  *string           `json:"reminder,omitempty"`
	Lang      *string           `json:"lang,omitempty"` // the language of the letters for a person who chose none for the site
}

func usual() Settings {
	return Settings{
		Topics: map[Topic]Channel{
			Replies:    {true, Digest, true},
			Messages:   {true, Digest, true},
			Checks:     {true, Digest, true},
			Thanks:     {true, NoMail, false},
			Followers:  {true, NoMail, false},
			Groups:     {true, Digest, false},
			Tags:       {true, Digest, false},
			Questions:  {false, NoMail, false},
			Moderation: {true, Soon, true},
		},
		Letters: EachDay, QuietFrom: 22, QuietTo: 7,
	}
}

type personRow struct {
	Person    id.ID
	Letters   Letters
	QuietFrom int
	QuietTo   int
	Zone      string
	Lang      string
	Stop      string
	Remind    int // the minute of the day, or -1
	Reminded  time.Time
	Missed    int // the reminders after the last visit
	Week      bool
	WeekSent  time.Time
}

// settings returns the settings of a person, and the row with the parts that the person does not see.
func settings(tx *db.Tx, person id.ID) (x Settings, r personRow, err error) {
	x = usual()
	r = personRow{Person: person, Letters: x.Letters, QuietFrom: x.QuietFrom, QuietTo: x.QuietTo, Remind: noReminder}
	list, err := tx.All[personRow]("SELECT person, letters, quiet_from, quiet_to, zone, lang, stop, remind, reminded, missed, week, week_sent FROM notify_person WHERE person = ?", person)
	if err != nil {
		return x, r, err
	}
	if len(list) > 0 {
		r = list[0]
		x.Letters, x.QuietFrom, x.QuietTo, x.Zone = r.Letters, r.QuietFrom, r.QuietTo, r.Zone
		x.Week, x.Reminder = r.Week, clock(r.Remind)
	}
	type channel struct {
		Topic Topic
		Page  bool
		Mail  Mail
		Push  bool
	}
	for c, err := range tx.Rows[channel]("SELECT topic, page, mail, push FROM notify_channel WHERE person = ?", person) {
		if err != nil {
			return x, r, err
		}
		if _, ok := x.Topics[c.Topic]; ok {
			x.Topics[c.Topic] = Channel{c.Page, c.Mail, c.Push}
		}
	}
	return x, r, nil
}

func save(tx *db.Tx, r personRow) error {
	_, err := tx.Exec("INSERT INTO notify_person (person, letters, quiet_from, quiet_to, zone, lang, stop, remind, reminded, missed, week, week_sent) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (person) DO UPDATE SET letters = excluded.letters, quiet_from = excluded.quiet_from, quiet_to = excluded.quiet_to, zone = excluded.zone, lang = excluded.lang, stop = excluded.stop, remind = excluded.remind, reminded = excluded.reminded, missed = excluded.missed, week = excluded.week, week_sent = excluded.week_sent",
		r.Person, string(r.Letters), r.QuietFrom, r.QuietTo, r.Zone, r.Lang, r.Stop, r.Remind, r.Reminded, r.Missed, r.Week, r.WeekSent)
	return err
}

// Settings returns the settings of the viewer.
func (s *Service) Settings(ctx context.Context, v access.Viewer) (x Settings, err error) {
	if !v.SignedIn() {
		return x, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		x, _, err = settings(tx, v.User)
		return err
	})
	s.trim(x)
	return x, err
}

// trim takes the topics away that this site does not have.
func (s *Service) trim(x Settings) {
	has := s.Topics()
	maps.DeleteFunc(x.Topics, func(t Topic, _ Channel) bool { return !slices.Contains(has, t) })
}

func (c Change) check(s *Service) error {
	all := s.Topics()
	for t, x := range c.Topics {
		if !slices.Contains(all, t) {
			return errs.Field("topics", "there is no topic %q", t)
		}
		if t == Moderation && x != usual().Topics[t] {
			return errs.Field("topics", "nobody can switch off the decisions of moderators")
		}
		if !slices.Contains([]Mail{NoMail, Digest, Soon}, x.Mail) {
			return errs.Field("topics", "the mail of a topic is off, digest or soon")
		}
	}
	if c.Letters != nil && !slices.Contains([]Letters{Never, EachDay, Weekly}, *c.Letters) {
		return errs.Field("letters", "the letters are off, day or week")
	}
	for _, h := range []struct {
		field string
		hour  *int
	}{{"quiet_from", c.QuietFrom}, {"quiet_to", c.QuietTo}} {
		if h.hour != nil && (*h.hour < 0 || *h.hour > 23) {
			return errs.Field(h.field, "an hour is a number from 0 to 23")
		}
	}
	if c.Zone != nil {
		if _, err := zone(*c.Zone); err != nil {
			return errs.Field("zone", "there is no time zone with this name")
		}
	}
	if c.Lang != nil && len(*c.Lang) > 200 {
		return errs.Field("lang", "this is not a language")
	}
	if c.Week != nil && *c.Week && !s.HasWeek() {
		return errs.Field("week", "this site sends no letter for the week")
	}
	if c.Reminder != nil {
		if n, err := minute(*c.Reminder); err != nil {
			return err
		} else if n >= 0 && !s.HasReminder() {
			return errs.Field("reminder", "this site sends no reminders")
		}
	}
	return nil
}

// Set changes the settings of the viewer. What waits for a letter or a push message that the person does not want any more does not go out.
func (s *Service) Set(ctx context.Context, v access.Viewer, c Change) (x Settings, err error) {
	if !v.SignedIn() {
		return x, errSignIn
	}
	if err := c.check(s); err != nil {
		return x, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		var r personRow
		if x, r, err = settings(tx, v.User); err != nil {
			return err
		}
		for t, ch := range c.Topics {
			x.Topics[t] = ch
			if _, err := tx.Exec("INSERT INTO notify_channel (person, topic, page, mail, push) VALUES (?, ?, ?, ?, ?) ON CONFLICT (person, topic) DO UPDATE SET page = excluded.page, mail = excluded.mail, push = excluded.push", v.User, string(t), ch.Page, string(ch.Mail), ch.Push); err != nil {
				return err
			}
			var of []string
			for w, topic := range topics {
				if topic == t {
					of = append(of, string(w))
				}
			}
			if !ch.Push {
				if _, err := tx.Exec("UPDATE notify_item SET push = 0 WHERE person = ? AND push = 1 AND what {{in texts}}", v.User, db.List(of)); err != nil {
					return err
				}
			}
			if ch.Mail == NoMail {
				if _, err := tx.Exec("UPDATE notify_item SET mail = 0 WHERE person = ? AND mail > 0 AND what {{in texts}}", v.User, db.List(of)); err != nil {
					return err
				}
			}
		}
		for _, f := range []struct{ to, from *int }{{&x.QuietFrom, c.QuietFrom}, {&x.QuietTo, c.QuietTo}} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
		if c.Letters != nil {
			x.Letters = *c.Letters
		}
		if c.Zone != nil {
			x.Zone = *c.Zone
		}
		if c.Lang != nil {
			r.Lang = *c.Lang
		}
		// What was due before the change does not go out after it.
		if c.Week != nil && *c.Week != x.Week {
			x.Week, r.Week, r.WeekSent = *c.Week, *c.Week, s.now()
		}
		if c.Reminder != nil && *c.Reminder != x.Reminder {
			if r.Remind, err = minute(*c.Reminder); err != nil {
				return err
			}
			x.Reminder, r.Reminded, r.Missed = *c.Reminder, s.now(), 0
		}
		r.Letters, r.QuietFrom, r.QuietTo, r.Zone = x.Letters, x.QuietFrom, x.QuietTo, x.Zone
		if x.Letters == Never {
			if err := noLetters(tx, v.User); err != nil {
				return err
			}
		}
		return save(tx, r)
	})
	s.trim(x)
	return x, err
}

func noLetters(tx *db.Tx, person id.ID) error {
	_, err := tx.Exec("UPDATE notify_item SET mail = 0 WHERE person = ? AND mail > 0", person)
	return err
}

// Stop ends the letters of one kind to the person whose letter had this code: StopNews, StopWeek or StopReminder. The person does not sign in for it.
func (s *Service) Stop(ctx context.Context, code, of string) error {
	wrong := errs.New(errs.NotFound, "this link is not from a letter of this site")
	if !slices.Contains([]string{StopNews, StopWeek, StopReminder}, of) {
		return wrong
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		list, err := tx.All[id.ID]("SELECT person FROM notify_person WHERE stop = ? AND stop <> ''", code)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return wrong
		}
		switch of {
		case StopWeek:
			_, err = tx.Exec("UPDATE notify_person SET week = 0 WHERE person = ?", list[0])
			return err
		case StopReminder:
			_, err = tx.Exec("UPDATE notify_person SET remind = ? WHERE person = ?", noReminder, list[0])
			return err
		}
		if _, err := tx.Exec("UPDATE notify_person SET letters = ? WHERE person = ?", string(Never), list[0]); err != nil {
			return err
		}
		return noLetters(tx, list[0])
	})
}

// zone finds a time zone. The name Local is the zone of the server, and no person means that.
func zone(name string) (*time.Location, error) {
	if name == "Local" || len(name) > 64 {
		return nil, errs.New(errs.Invalid, "there is no time zone with this name")
	}
	return time.LoadLocation(name)
}

// quiet says whether the person wants no letters and no push messages at this moment.
func (x Settings) quiet(now time.Time) bool {
	h := now.In(x.where()).Hour()
	if x.QuietFrom <= x.QuietTo {
		return h >= x.QuietFrom && h < x.QuietTo
	}
	return h >= x.QuietFrom || h < x.QuietTo
}

func (x Settings) where() *time.Location {
	where, err := zone(x.Zone)
	if err != nil {
		return time.UTC
	}
	return where
}

// digest returns the last moment at which a digest was due. All things before it that wait are in the next letter.
func (x Settings) digest(now time.Time) time.Time {
	y, m, d := now.In(x.where()).Date()
	for {
		t := time.Date(y, m, d, x.QuietTo, 0, 0, 0, x.where())
		if !t.After(now) && (x.Letters != Weekly || t.Weekday() == time.Monday) {
			return t
		}
		d--
	}
}

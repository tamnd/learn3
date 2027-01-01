package notify

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail"
)

// Lesson is the next thing that a person can learn.
type Lesson struct {
	Number  string // of the section, or empty
	Title   string
	URL     string // without the address of the site. When it is empty, there is nothing next
	Minutes int    // 0 when nobody knows

	Did  bool      // the person learned something today already
	Seen time.Time // the last visit of the person
}

// Work is what a person did in the last seven days.
type Work struct {
	Days      int // with work. When it is 0, there is no letter
	Sections  int
	Exercises int
	Sentences int // about what the person understood
	Goals     []Goal
	Next      Lesson
}

// Goal is what the people of one group read together. It has no names, because a letter goes through the computers of others.
type Goal struct {
	Group     string
	Title     string // of the chapter
	People    int    // who show their place
	Read, All int    // sections, for all these people together
}

// The letters that a person can stop on their own, with the word at the end of the link.
const (
	StopNews     = ""         // all letters about notifications
	StopWeek     = "week"     // the letter of the week
	StopReminder = "reminder" // the reminder to learn
)

const (
	noReminder = -1
	remindLate = 2 * time.Hour  // a reminder that is later than this does not go out
	weekLate   = 24 * time.Hour // the same for the letter of the week
	weekHour   = 17             // on Sunday
	mostMissed = 3              // reminders without a visit
	visitStep  = time.Hour      // the time of a visit can be older than the visit by this
)

// HasReminder says whether the site can remind a person to learn.
func (s *Service) HasReminder() bool { return s.opt.Next != nil && (s.HasPush() || s.HasMail()) }

// HasWeek says whether the site can send the letter of the week.
func (s *Service) HasWeek() bool { return s.opt.Week != nil && s.HasMail() }

// minute reads a time of the day, as "19:00". An empty text means no reminder.
func minute(text string) (int, error) {
	if text == "" {
		return noReminder, nil
	}
	t, err := time.Parse("15:04", text)
	if err != nil || len(text) != len("15:04") {
		return 0, errs.Field("reminder", "write the time of the reminder as 19:00")
	}
	return t.Hour()*60 + t.Minute(), nil
}

func clock(minute int) string {
	if minute < 0 {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// last returns the last moment that was at this minute of a day and that is not after now. The days are all days, or only Sundays.
func last(now time.Time, where *time.Location, minute int, sunday bool) time.Time {
	y, m, d := now.In(where).Date()
	for ; ; d-- {
		t := time.Date(y, m, d, minute/60, minute%60, 0, 0, where)
		if !t.After(now) && (!sunday || t.Weekday() == time.Sunday) {
			return t
		}
	}
}

// habits sends the reminders and the letters of the week that are due.
func (s *Service) habits(ctx context.Context) error {
	var problems []error
	if s.HasReminder() {
		problems = append(problems, s.all(ctx, s.remind, "SELECT person FROM notify_person WHERE remind >= 0 ORDER BY person"))
	}
	if s.HasWeek() {
		problems = append(problems, s.all(ctx, s.week, "SELECT person FROM notify_person WHERE week = 1 ORDER BY person"))
	}
	return errors.Join(problems...)
}

// learner returns the settings of a person, and the person as a viewer with their time and their language. It is not ok for a person who left.
func (s *Service) learner(ctx context.Context, person id.ID) (x Settings, r personRow, v access.Viewer, ok bool, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		x, r, err = settings(tx, person)
		return err
	})
	if err != nil {
		return x, r, v, false, err
	}
	if v, err = s.opt.Viewer(ctx, person); err != nil {
		if errs.KindOf(err) == errs.NotFound {
			err = nil
		}
		return x, r, v, false, err
	}
	x.Zone, v.Lang = cmp.Or(x.Zone, v.Zone), cmp.Or(v.Lang, r.Lang)
	v.Zone = x.Zone
	return x, r, v, true, nil
}

// remind sends the reminder of one person when its time came. The person chose this time, so it also counts in the quiet hours.
func (s *Service) remind(ctx context.Context, person id.ID) error {
	now := s.now()
	x, r, v, ok, err := s.learner(ctx, person)
	if err != nil || !ok || r.Remind < 0 {
		return err
	}
	due := last(now, x.where(), r.Remind, false)
	if !due.After(r.Reminded) || now.Sub(due) > remindLate {
		return nil
	}
	next, err := s.opt.Next(access.With(ctx, v), v)
	if err != nil {
		return err
	}
	var devices []deviceRow
	if s.HasPush() {
		if devices, _, err = s.open(ctx, person); err != nil {
			return err
		}
	}
	to := ""
	if len(devices) == 0 && s.HasMail() {
		if to, err = s.opt.Address(ctx, person); err != nil {
			return err
		}
	}
	missed, old := r.Missed, r.Remind
	if next.Did || next.Seen.After(r.Reminded.Add(-visitStep)) {
		missed = 0
	}
	send := !next.Did && next.URL != "" && (len(devices) > 0 || to != "")
	if send {
		missed++
	}
	ends := send && missed >= mostMissed
	if ends {
		r.Remind = noReminder
	}
	// The row changes before the message goes out. So a reminder can get lost, and it never comes two times.
	claimed := false
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE notify_person SET remind = ?, reminded = ?, missed = ? WHERE person = ? AND remind = ? AND reminded = ?", r.Remind, now, missed, person, old, r.Reminded)
		claimed = n > 0
		return err
	})
	if err != nil || !claimed || !send {
		return err
	}
	d := habit{Lesson: next, Ends: ends}
	if len(devices) == 0 {
		return s.write(ctx, v, to, "reminder", StopReminder, d)
	}
	title, err := write(v.Lang, "lesson", next)
	if err != nil {
		return err
	}
	body, err := write(v.Lang, "reminds", d)
	if err != nil {
		return err
	}
	return s.deliver(ctx, devices, []note{{Title: title, Body: body, URL: next.URL, Tag: "reminder"}})
}

// week sends the letter of the week to one person on Sunday.
func (s *Service) week(ctx context.Context, person id.ID) error {
	now := s.now()
	x, r, v, ok, err := s.learner(ctx, person)
	if err != nil || !ok || !r.Week {
		return err
	}
	due := last(now, x.where(), weekHour*60, true)
	if !due.After(r.WeekSent) || now.Sub(due) > weekLate || x.quiet(now) {
		return nil
	}
	to, err := s.opt.Address(ctx, person)
	if err != nil {
		return err
	}
	if to != "" {
		work, err := s.opt.Week(access.With(ctx, v), v)
		if err != nil {
			return err
		}
		if work.Days > 0 {
			if err := s.write(ctx, v, to, "week", StopWeek, habit{Work: work, Lesson: work.Next}); err != nil {
				return err
			}
		}
	}
	return s.exec(ctx, "UPDATE notify_person SET week_sent = ? WHERE person = ?", now, person)
}

// habit has the words of a reminder and of a letter of the week.
type habit struct {
	Site, Handle   string
	Lesson         Lesson
	Work           Work
	Ends           bool // this is the last reminder
	URL            string
	Settings, Stop string
}

// write sends a letter that has its own link to stop it.
func (s *Service) write(ctx context.Context, v access.Viewer, to, name, stop string, d habit) error {
	people, err := s.opt.People.People(ctx, []id.ID{v.User})
	if err != nil {
		return err
	}
	code, err := s.code(ctx, v.User)
	if err != nil {
		return err
	}
	d.Site, d.Handle, d.Settings, d.Stop = s.opt.Site, people[v.User].Handle, s.opt.URL+SettingsPath, s.opt.URL+StopPath+code+"?of="+stop
	if d.Lesson.URL != "" {
		d.URL = s.opt.URL + d.Lesson.URL
	}
	all, err := write(v.Lang, name, d)
	if err != nil {
		return err
	}
	subject, text, _ := strings.Cut(all, "\n")
	return s.opt.Mail.Send(ctx, mail.Message{To: to, Subject: subject, Text: text, Stop: d.Stop})
}

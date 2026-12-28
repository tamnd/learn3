package meet

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	// calendar is the kind of the thing that a secret link opens. The key is the person.
	calendar ref.Kind = "calendar"

	keepDays     = 90   // for so long a meeting that is over stays in the calendar
	mostCalendar = 1000 // meetings in one calendar
)

var errNoCalendar = errs.New(errs.NotFound, "this calendar does not exist any more")

// NewCalendar makes the secret address of the calendar of the viewer and returns its secret, which cannot be shown again. The address before it stops at once.
func (s *Service) NewCalendar(ctx context.Context, v access.Viewer) (secret string, err error) {
	if !v.SignedIn() {
		return "", errSignIn
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return "", err
	}
	own := ref.Of(calendar, v.User)
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := access.DeleteLinksOf(tx, own); err != nil {
			return err
		}
		_, secret, err = access.NewLink(tx, v.User, own, time.Time{})
		return err
	})
	return secret, err
}

// CalendarMade says when the viewer made the secret address of their calendar. The time is zero when they have none.
func (s *Service) CalendarMade(ctx context.Context, v access.Viewer) (made time.Time, err error) {
	if !v.SignedIn() {
		return made, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err := access.Links(tx, ref.Of(calendar, v.User))
		if len(list) > 0 {
			made = list[0].Made
		}
		return err
	})
	return made, err
}

// StopCalendar takes the secret address of the viewer away.
func (s *Service) StopCalendar(ctx context.Context, v access.Viewer) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.db.Write(ctx, func(tx *db.Tx) error { return access.DeleteLinksOf(tx, ref.Of(calendar, v.User)) })
}

// ByCalendar returns the meetings that the person with this secret can read now.
func (s *Service) ByCalendar(ctx context.Context, secret string) ([]Meeting, error) {
	var person id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		x, err := access.OpenLink(tx, secret)
		if err != nil {
			return err
		}
		if n, ok := x.ID(); ok && x.Kind == calendar {
			person = n
		}
		return nil
	})
	if errs.KindOf(err) == errs.NotFound || err == nil && person == 0 {
		return nil, errNoCalendar
	}
	if err != nil {
		return nil, err
	}
	v, err := s.opt.Viewer(ctx, person)
	if errs.KindOf(err) == errs.NotFound {
		err = errNoCalendar
	}
	if err != nil {
		return nil, err
	}
	return s.mine(ctx, v, s.now().AddDate(0, 0, -keepDays), mostCalendar)
}

// Write writes meetings as an iCalendar file (RFC 5545), which calendar programs read. Site is the address of the site, as "https://learn.example.org", and name is the name of the calendar.
func Write(site, name string, list []Meeting) []byte {
	host := site
	if u, err := url.Parse(site); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	var b bytes.Buffer
	put := func(format string, args ...any) { fold(&b, fmt.Sprintf(format, args...)) }
	put("BEGIN:VCALENDAR")
	put("VERSION:2.0")
	put("PRODID:-//learn3//meetings//EN")
	put("CALSCALE:GREGORIAN")
	put("X-WR-CALNAME:%s", escape(name))
	put("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	put("X-PUBLISHED-TTL:PT1H")
	for _, m := range list {
		put("BEGIN:VEVENT")
		put("UID:%s@%s", m.ID, host)
		put("SEQUENCE:%d", m.Version-1)
		put("DTSTAMP:%s", stamp(m.Changed))
		put("LAST-MODIFIED:%s", stamp(m.Changed))
		put("DTSTART:%s", stamp(m.Starts))
		put("DTEND:%s", stamp(m.Ends))
		put("SUMMARY:%s", escape(m.Title))
		if m.Place != "" {
			put("LOCATION:%s", escape(m.Place))
		}
		text := m.Group.Title
		if m.Note != "" {
			text = strings.TrimSpace(text + "\n\n" + m.Note)
		}
		if text != "" {
			put("DESCRIPTION:%s", escape(text))
		}
		put("URL:%s", site+m.URL())
		put("END:VEVENT")
	}
	put("END:VCALENDAR")
	return b.Bytes()
}

func stamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// escape writes a text as the format wants it. A control character has no place there.
func escape(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, text)
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(text)
}

// fold writes one line. A line has at most 75 bytes, and the rest goes on in the next one after a space.
func fold(b *bytes.Buffer, text string) {
	room := 75
	for len(text) > room {
		n := room
		for n > 1 && !utf8.RuneStart(text[n]) {
			n--
		}
		b.WriteString(text[:n] + "\r\n ")
		text, room = text[n:], 74
	}
	b.WriteString(text + "\r\n")
}

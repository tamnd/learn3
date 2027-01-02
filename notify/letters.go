package notify

import (
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"slices"
	"strings"
	"text/template"
	"time"

	"golang.org/x/text/language"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/ref"
)

//go:embed letters/*.txt
var letterFiles embed.FS

// The first language is for a reader with none of them.
var (
	letterLangs = []language.Tag{language.English, language.Vietnamese}
	letterMatch = language.NewMatcher(letterLangs)
	letters     = map[language.Tag]*template.Template{}
)

func init() {
	for _, l := range letterLangs {
		letters[l] = template.Must(template.ParseFS(letterFiles, "letters/"+l.String()+".txt"))
	}
}

// The addresses of the pages. The code of a letter comes after StopPath.
const (
	URL          = "/notifications"
	SettingsPath = "/notifications/settings"
	StopPath     = "/notifications/stop/"
)

const (
	mostLines  = 20 // of a letter
	mostErrors = 5  // letters that fail, and then the mail server has a problem
	titleRunes = 100
	waitTime   = 10 * 24 * time.Hour // for a letter that the mail server does not take
)

// Jobs returns the work with a schedule.
func (s *Service) Jobs() []job.Job {
	list := []job.Job{{Name: "notify.clean", When: job.Daily(3, 40), Run: s.clean}}
	if s.opt.Offer != nil {
		list = append(list, job.Job{Name: "notify.offer", When: job.Every(30 * time.Minute), Run: s.offerAll})
	}
	if s.HasPush() {
		list = append(list, job.Job{Name: "notify.push", When: job.Every(2 * time.Minute), Run: s.pushAll})
	}
	if s.HasReminder() || s.HasWeek() {
		list = append(list, job.Job{Name: "notify.habits", When: job.Every(5 * time.Minute), Run: s.habits})
	}
	if s.HasMail() {
		list = append(list, job.Job{Name: "notify.mail", When: job.Every(2 * time.Minute), Run: s.post})
	}
	return list
}

// clean deletes old lines.
func (s *Service) clean(ctx context.Context) error {
	now := s.now()
	if err := s.exec(ctx, "DELETE FROM notify_item WHERE at < ?", now.Add(-keepRows)); err != nil {
		return err
	}
	if err := s.forget(ctx); err != nil {
		return err
	}
	if err := s.exec(ctx, "UPDATE notify_item SET mail = 0 WHERE mail > 0 AND at < ?", now.Add(-waitTime)); err != nil {
		return err
	}
	var many []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		many, err = tx.All[id.ID]("SELECT person FROM notify_item GROUP BY person HAVING COUNT(*) > ?", mostRows)
		return err
	})
	if err != nil {
		return err
	}
	for _, p := range many {
		if err := s.exec(ctx, "DELETE FROM notify_item WHERE person = ? AND id <= (SELECT id FROM notify_item WHERE person = ? ORDER BY id DESC LIMIT 1 OFFSET ?)", p, p, mostRows); err != nil {
			return err
		}
	}
	return nil
}

// post sends the letters that are due.
func (s *Service) post(ctx context.Context) error {
	type waiting struct {
		Person id.ID
		Mail   int
		At     time.Time // of the first one
	}
	var list []waiting
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[waiting]("SELECT person, mail, MIN(at) AS at FROM notify_item WHERE mail > 0 GROUP BY person, mail ORDER BY person, mail")
		return err
	})
	if err != nil {
		return err
	}
	now := s.now()
	var problems []error
	var done id.ID
	for _, w := range list {
		if w.Person == done {
			continue
		}
		var x Settings
		var r personRow
		if err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
			x, r, err = settings(tx, w.Person)
			return err
		}); err != nil {
			return err
		}
		if x.quiet(now) || w.Mail == 1 && !w.At.Before(x.digest(now)) {
			continue
		}
		done = w.Person
		if err := s.send(ctx, x, r, now); err != nil {
			if ctx.Err() != nil {
				return err
			}
			// One address that the server does not take must not stop the letters to all others.
			if problems = append(problems, err); len(problems) == mostErrors {
				break
			}
		}
	}
	return errors.Join(problems...)
}

// line is one line of a letter, and the text of a push message.
type line struct {
	Who    []string // handles
	Others int
	What   What
	More   string
	Title  string
}

func (i Item) line() line {
	l := line{Others: i.Others, What: i.What, More: i.More, Title: title(i)}
	for _, p := range i.People {
		l.Who = append(l.Who, "@"+p.Handle)
	}
	return l
}

// send writes one letter with all that is due for a person.
func (s *Service) send(ctx context.Context, x Settings, r personRow, now time.Time) error {
	var rows []row
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		rows, err = tx.All[row](columns+"WHERE person = ? AND (mail = 2 OR mail = 1 AND at < ?) ORDER BY id DESC", r.Person, x.digest(now))
		return err
	})
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]id.ID, len(rows))
	for i, x := range rows {
		ids[i] = x.ID
	}
	if err := s.letter(ctx, r, rows); err != nil {
		return err
	}
	return s.exec(ctx, "UPDATE notify_item SET mail = 0 WHERE person = ? AND id {{in ids}}", r.Person, db.List(ids))
}

func (s *Service) letter(ctx context.Context, r personRow, rows []row) error {
	v, err := s.opt.Viewer(ctx, r.Person)
	if err != nil {
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		return err
	}
	to, err := s.opt.Address(ctx, r.Person)
	if err != nil || to == "" {
		return err
	}
	items, err := s.lines(ctx, v, rows)
	if err != nil || len(items) == 0 {
		return err
	}
	people, err := s.opt.People.People(ctx, []id.ID{r.Person})
	if err != nil {
		return err
	}
	code, err := s.code(ctx, r.Person)
	if err != nil {
		return err
	}
	data := struct {
		Site, Handle        string
		Lines               []line
		More                bool // than the lines
		List, Settings, End string
	}{Site: s.opt.Site, Handle: people[r.Person].Handle, List: s.opt.URL + URL, Settings: s.opt.URL + SettingsPath, End: s.opt.URL + StopPath + code}
	if len(items) > mostLines {
		items, data.More = items[:mostLines], true
	}
	for _, i := range items {
		data.Lines = append(data.Lines, i.line())
	}
	lang := v.Lang
	if lang == "" {
		lang = r.Lang
	}
	all, err := write(lang, "letter", data)
	if err != nil {
		return err
	}
	subject, text, _ := strings.Cut(all, "\n")
	return s.opt.Mail.Send(ctx, mail.Message{To: to, Subject: subject, Text: text, Stop: data.End})
}

// code returns the secret for the links that stop the letters of a person. They are the same in all letters.
func (s *Service) code(ctx context.Context, person id.ID) (code string, err error) {
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		_, r, err := settings(tx, person)
		if err != nil {
			return err
		}
		if code = r.Stop; code != "" {
			return nil
		}
		code = strings.ToLower(rand.Text())
		r.Stop = code
		return save(tx, r)
	})
	return code, err
}

// all does some work for each person that a query finds. The problem of one person does not stop the work for the others, but many of them do.
func (s *Service) all(ctx context.Context, work func(ctx context.Context, person id.ID) error, query string, args ...any) error {
	var people []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		people, err = tx.All[id.ID](query, args...)
		return err
	})
	if err != nil {
		return err
	}
	var problems []error
	for _, p := range people {
		if err := work(ctx, p); err != nil {
			if ctx.Err() != nil {
				return err
			}
			if problems = append(problems, err); len(problems) == mostErrors {
				break
			}
		}
	}
	return errors.Join(problems...)
}

// title returns the name of the thing that a line is about. A post and a message have no title, and their cards have the first words of the text. The title of a conversation has the names of its people. None of this is in a letter, because a letter goes through the computers of others.
func title(i Item) string {
	c := i.About
	if c.Ref.IsZero() || i.What.daily() {
		c = i.Object
	}
	if slices.Contains([]ref.Kind{"", ref.Post, ref.Message, ref.User, ref.Conversation}, c.Ref.Kind) {
		return ""
	}
	t := []rune(strings.Join(strings.Fields(c.Title), " "))
	if len(t) > titleRunes {
		t = append(t[:titleRunes], '…')
	}
	return string(t)
}

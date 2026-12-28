package notify

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/webpush"
)

const (
	mostDevices = 20             // of one person
	mostPushes  = 3              // messages at one time. When there are more lines, one message has their number
	pushTime    = 24 * time.Hour // as long as a message waits for a device that is not there
	keepDevices = 90 * 24 * time.Hour
)

var errNoPush = errs.New(errs.Off, "this site sends no push notifications")

// Device is a browser that gets push messages.
type Device struct {
	ID   id.ID     `json:"id"`
	Name string    `json:"name"` // as "Firefox on Linux", or empty
	At   time.Time `json:"at"`   // when the person agreed
	Here bool      `json:"here,omitzero"`
}

type deviceRow struct {
	ID       id.ID
	Session  id.ID
	Endpoint string
	P256dh   string
	Auth     string
	At       time.Time
}

// HasPush says whether the site can send push messages.
func (s *Service) HasPush() bool { return s.opt.Push != nil && s.opt.Sessions != nil }

func (s *Service) key(ctx context.Context) (k webpush.Key, err error) {
	const find = "SELECT secret FROM notify_key WHERE id = 1"
	var list []string
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[string](find)
		return err
	})
	if err != nil {
		return k, err
	}
	if len(list) == 0 {
		if k, err = webpush.NewKey(); err != nil {
			return k, err
		}
		// Another process can do the same at this moment. The first one wins.
		err = s.db.Write(ctx, func(tx *db.Tx) error {
			if _, err := tx.Exec("INSERT INTO notify_key (id, secret) VALUES (1, ?) ON CONFLICT (id) DO NOTHING", k.Secret()); err != nil {
				return err
			}
			list, err = tx.All[string](find)
			return err
		})
		if err != nil {
			return k, err
		}
	}
	return webpush.ParseKey(list[0])
}

// PushKey returns the public key of the site. A page gives it to the browser when the person agrees.
func (s *Service) PushKey(ctx context.Context) (string, error) {
	if !s.HasPush() {
		return "", errNoPush
	}
	k, err := s.key(ctx)
	if err != nil {
		return "", err
	}
	return k.Public(), nil
}

func (s *Service) browser(v access.Viewer) error {
	switch {
	case !v.SignedIn():
		return errSignIn
	case !s.HasPush():
		return errNoPush
	case v.Session == 0:
		return errs.New(errs.Denied, "only a browser that is signed in can get push notifications")
	}
	return nil
}

// AddDevice sends the news of the viewer to this browser from now on, and a first message at once. A browser has one subscription, so an older one of the same session goes away.
func (s *Service) AddDevice(ctx context.Context, v access.Viewer, sub webpush.Subscription) error {
	if err := s.browser(v); err != nil {
		return err
	}
	switch err := sub.Check(); {
	case errors.Is(err, webpush.ErrService):
		return errs.New(errs.Invalid, "this site does not know the push service of this browser")
	case err != nil:
		return errs.New(errs.Invalid, "the browser gave a broken address for push notifications")
	}
	d := deviceRow{ID: s.opt.IDs.Next(), Session: v.Session, Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth, At: s.now()}
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM notify_device WHERE endpoint = ? OR session = ?", d.Endpoint, d.Session); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO notify_device (id, person, session, endpoint, p256dh, auth, at) VALUES (?, ?, ?, ?, ?, ?, ?)", d.ID, v.User, d.Session, d.Endpoint, d.P256dh, d.Auth, d.At); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM notify_device WHERE person = ? AND id NOT IN (SELECT id FROM notify_device WHERE person = ? ORDER BY id DESC LIMIT ?)", v.User, v.User, mostDevices)
		return err
	})
	if err != nil {
		return err
	}
	title, err := write(v.Lang, "hello", nil)
	if err != nil {
		return err
	}
	body, err := write(v.Lang, "hello_more", s.opt.Site)
	if err != nil {
		return err
	}
	return s.deliver(ctx, []deviceRow{d}, []note{{Title: title, Body: body, URL: URL, Tag: "hello"}})
}

// KeepDevice binds a browser that already gets push messages for the viewer to their present session. A browser needs this after a new sign-in. For a browser that the site does not know, the error has the kind NotFound.
func (s *Service) KeepDevice(ctx context.Context, v access.Viewer, endpoint string) error {
	if err := s.browser(v); err != nil {
		return err
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if _, err := tx.Exec("DELETE FROM notify_device WHERE session = ? AND endpoint <> ?", v.Session, endpoint); err != nil {
			return err
		}
		n, err := tx.Exec("UPDATE notify_device SET session = ? WHERE endpoint = ? AND person = ?", v.Session, endpoint, v.User)
		if err == nil && n == 0 {
			return errs.New(errs.NotFound, "this browser gets no push notifications")
		}
		return err
	})
}

// open returns the devices of a person where the person is still signed in, with the names of their browsers.
func (s *Service) open(ctx context.Context, person id.ID) (list []deviceRow, names map[id.ID]string, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[deviceRow]("SELECT id, session, endpoint, p256dh, auth, at FROM notify_device WHERE person = ? ORDER BY id DESC", person)
		return err
	})
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	if names, err = s.opt.Sessions(ctx, person); err != nil {
		return nil, nil, err
	}
	list = slices.DeleteFunc(list, func(d deviceRow) bool { _, ok := names[d.Session]; return !ok })
	return list, names, nil
}

// Devices returns the devices of the viewer, the newest first.
func (s *Service) Devices(ctx context.Context, v access.Viewer) ([]Device, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	out := []Device{}
	if !s.HasPush() {
		return out, nil
	}
	list, names, err := s.open(ctx, v.User)
	for _, d := range list {
		out = append(out, Device{d.ID, names[d.Session], d.At, v.Session != 0 && d.Session == v.Session})
	}
	return out, err
}

// RemoveDevice sends nothing to a device of the viewer any more.
func (s *Service) RemoveDevice(ctx context.Context, v access.Viewer, device id.ID) error {
	if !v.SignedIn() {
		return errSignIn
	}
	return s.exec(ctx, "DELETE FROM notify_device WHERE id = ? AND person = ?", device, v.User)
}

// note is what the script in the browser gets.
type note struct {
	Title string `json:"title"`
	Body  string `json:"body,omitzero"`
	URL   string `json:"url"`
	Tag   string `json:"tag"` // a new note takes the place of an older one with the same tag
}

// deliver gives notes to the sender, which does not wait for the push services.
func (s *Service) deliver(ctx context.Context, to []deviceRow, notes []note) error {
	if len(to) == 0 || len(notes) == 0 {
		return nil
	}
	key, err := s.key(ctx)
	if err != nil {
		return err
	}
	var problems []error
	for _, n := range notes {
		body, err := json.Marshal(n)
		if err != nil {
			return err
		}
		for _, d := range to {
			gone := func() {
				ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
				defer stop()
				// After an error here the device is still there. Then the next message finds out the same.
				_ = s.exec(ctx, "DELETE FROM notify_device WHERE id = ? AND endpoint = ?", d.ID, d.Endpoint)
			}
			err := s.opt.Push.Send(ctx, webpush.Message{
				Key: key, To: webpush.Subscription{Endpoint: d.Endpoint, P256dh: d.P256dh, Auth: d.Auth},
				Body: body, TTL: pushTime, Topic: n.Tag, Gone: gone,
			})
			if errors.Is(err, webpush.ErrGone) {
				gone()
			} else if err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}

// push sends what waits for the devices of a person, when it is not a quiet hour. Each thing goes out at most one time: a message that is lost is still in the list on the site, and the same message two times would be worse.
func (s *Service) push(ctx context.Context, person id.ID) error {
	devices, _, err := s.open(ctx, person)
	if err != nil {
		return err
	}
	var r personRow
	var fresh []id.ID
	var rows []row
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		var x Settings
		if x, r, err = settings(tx, person); err != nil || x.quiet(s.now()) {
			return err
		}
		if fresh, err = tx.All[id.ID]("UPDATE notify_item SET push = 0 WHERE person = ? AND push = 1 RETURNING id", person); err != nil || len(fresh) == 0 {
			return err
		}
		// A line can join a new thing with one that the person did not see yet.
		rows, err = tx.All[row](columns+"WHERE person = ? AND seen = 0 AND (shown = 1 OR id {{in ids}}) ORDER BY id DESC LIMIT ?", person, db.List(fresh), pageRows)
		return err
	})
	if err != nil || len(devices) == 0 || len(rows) == 0 {
		return err
	}
	v, err := s.opt.Viewer(ctx, person)
	if err != nil {
		if errs.KindOf(err) == errs.NotFound {
			return nil
		}
		return err
	}
	items, err := s.lines(ctx, v, rows)
	if err != nil {
		return err
	}
	items = slices.DeleteFunc(items, func(i Item) bool { return !slices.Contains(fresh, i.ID) })
	notes, err := notesOf(cmp.Or(v.Lang, r.Lang), items)
	if err != nil {
		return err
	}
	return s.deliver(ctx, devices, notes)
}

// notesOf writes the notes about some lines, the oldest first. A locked phone shows them to everybody who is near it, so they have no text of a post, as the letters.
func notesOf(lang string, items []Item) (list []note, err error) {
	if len(items) > mostPushes {
		title, err := write(lang, "many", len(items))
		return []note{{Title: title, URL: URL, Tag: "many"}}, err
	}
	for _, i := range slices.Backward(items) {
		l := i.line()
		n := note{Body: l.Title, URL: cmp.Or(i.Thing().URL, URL), Tag: string(i.What)}
		if i.What != Tagged {
			l.Title = ""
		} else {
			n.Body = ""
		}
		if n.Title, err = write(lang, "says", l); err != nil {
			return nil, err
		}
		if i.What.daily() || i.What == Acted {
			if i.What == Asked || i.What == Acted || i.Count > 1 {
				n.URL = URL
			}
		} else {
			n.Tag += " " + cmp.Or(i.About.Ref, i.Object.Ref).String()
		}
		list = append(list, n)
	}
	return list, nil
}

// Thing returns what a person wants to open from a line: the new thing, or what the things belong to when there is more than one.
func (i Item) Thing() ref.Card {
	if i.What == Tagged || i.Object.URL == "" || i.Count > 1 && i.About.URL != "" {
		return i.About
	}
	return i.Object
}

// pushAll sends what had to wait, as in the quiet hours.
func (s *Service) pushAll(ctx context.Context) error {
	var people []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		people, err = tx.All[id.ID]("SELECT DISTINCT person FROM notify_item WHERE push = 1 ORDER BY person")
		return err
	})
	if err != nil {
		return err
	}
	var problems []error
	for _, p := range people {
		if err := s.push(ctx, p); err != nil {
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

// forget deletes the old devices of sessions that are over. A device stays for some time after its session, because the person can sign in again in the same browser.
func (s *Service) forget(ctx context.Context) error {
	if !s.HasPush() {
		return nil
	}
	old := s.now().Add(-keepDevices)
	var people []id.ID
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		people, err = tx.All[id.ID]("SELECT DISTINCT person FROM notify_device WHERE at < ? ORDER BY person", old)
		return err
	})
	if err != nil {
		return err
	}
	for _, p := range people {
		names, err := s.opt.Sessions(ctx, p)
		if err != nil {
			return err
		}
		var open []id.ID
		for session := range names {
			open = append(open, session)
		}
		if err := s.exec(ctx, "DELETE FROM notify_device WHERE person = ? AND at < ? AND NOT session {{in ids}}", p, old, db.List(open)); err != nil {
			return err
		}
	}
	return nil
}

// write returns a text of the letters and the notes in a language.
func write(lang, name string, data any) (string, error) {
	_, n := language.MatchStrings(letterMatch, lang)
	var b strings.Builder
	err := letters[letterLangs[n]].ExecuteTemplate(&b, name, data)
	return b.String(), err
}

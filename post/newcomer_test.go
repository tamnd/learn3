package post

import (
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
)

func TestNewcomers(t *testing.T) {
	each(t, func(w *world) {
		w.new = Newcomers{Days: 3, Stayed: 2, Posts: 2, Replies: 3}
		w.many = true
		an := id.At(w.now) // signed up now
		refused := func(p id.ID, n Draft) {
			t.Helper()
			w.now = w.now.Add(time.Second)
			_, err := w.Create(w.ctx, w.as(p), n)
			w.kind(errs.TooMany, err)
		}
		first := w.add(an, Draft{Text: "one"})
		last := w.add(an, Draft{Text: "two"})
		refused(an, Draft{Text: "three"})
		// Replies have their own number, in all talks together.
		for range 3 {
			w.add(an, Draft{Text: "an answer", ReplyTo: first.ID})
		}
		refused(an, Draft{Text: "an answer", ReplyTo: last.ID})
		// A moderator who is new here has work to do.
		staff := w.as(an)
		staff.Staff = true
		_, err := w.Create(w.ctx, staff, Draft{Text: "three"})
		w.ok(err)

		// The next day has new numbers, and the account is still new.
		w.now = w.now.Add(25 * time.Hour)
		w.add(an, Draft{Text: "four"})
		w.add(an, Draft{Text: "five"})
		refused(an, Draft{Text: "six"})

		// After three days and enough posts, there is no limit.
		w.now = w.now.Add(50 * time.Hour)
		for range 5 {
			w.add(an, Draft{Text: "free"})
		}

		// An old account without posts is new too, and posts that a moderator hid do not help.
		a, b := w.add(lan, Draft{Text: "one"}), w.add(lan, Draft{Text: "two"})
		refused(lan, Draft{Text: "three"})
		w.hide(a.ID, true)
		w.now = w.now.Add(25 * time.Hour)
		w.add(lan, Draft{Text: "three"})
		w.add(lan, Draft{Text: "four"})
		refused(lan, Draft{Text: "five"})
		w.hide(a.ID, false)
		w.add(lan, Draft{Text: "five"})
		w.ok(w.Delete(w.ctx, w.as(lan), b.ID))
		refused(lan, Draft{Text: "six"})
	})
}

func TestPace(t *testing.T) {
	each(t, func(w *world) {
		w.opt.Pace = &pace.Limiter{PerMinute: 1, Burst: 5}
		p := w.add(kim, Draft{Text: "one"})
		w.add(kim, Draft{Text: "two"})
		_, err := w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "", Version: p.Version})
		w.kind(errs.Invalid, err) // a mistake costs nothing
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "uno", Version: p.Version})
		w.ok(err)
		_, err = w.Create(w.ctx, w.as(kim), Draft{Text: "three"})
		w.kind(errs.TooMany, err)
		w.add(lan, Draft{Text: "one"})
		_, err = w.Create(w.ctx, access.Viewer{}, Draft{Text: "one"})
		w.kind(errs.SignIn, err)
	})
}

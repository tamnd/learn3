package note

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/ref"
)

func (w *world) share(n Note, ends time.Time) Link {
	w.t.Helper()
	l, err := w.Share(w.ctx, kim, n.ID, ends)
	if err != nil {
		w.t.Fatal(err)
	}
	return l
}

func (w *world) opens(l Link, want bool) {
	w.t.Helper()
	_, err := w.Read(w.ctx, access.Viewer{}, doc.View{}, l.Secret)
	if want && err != nil {
		w.t.Errorf("the link does not work: %v", err)
	} else if !want {
		w.kind(err, errs.NotFound)
	}
}

func TestShare(t *testing.T) {
	each(t, func(w *world) {
		w.now = time.Now().Truncate(time.Millisecond) // the package access has its own clock
		w.create("Secret plan", "")
		n := w.create("Rank", "See [[kernel]] and [[Secret plan]].")
		_, err := w.Share(w.ctx, lan, n.ID, time.Time{})
		w.kind(err, errs.NotFound)
		_, err = w.Share(w.ctx, kim, n.ID, w.now)
		w.kind(err, errs.Invalid)

		l := w.share(n, time.Time{})
		s, err := w.Read(w.ctx, access.Viewer{}, doc.View{}, l.Secret)
		if err != nil || s.Title != "Rank" || s.Author.ID != kim.User {
			t.Fatalf("the shared note is %+v, %v", s, err)
		}
		if !strings.Contains(s.HTML, "/math/concept/kernel") {
			t.Errorf("the concept has no link: %s", s.HTML)
		}
		// The author sees the same page as everybody.
		mine, err := w.Read(w.ctx, kim, doc.View{}, l.Secret)
		if err != nil || mine.HTML != s.HTML || strings.Contains(s.HTML, "/notes/") || strings.Contains(s.HTML, "<x-") {
			t.Errorf("a private note is in the shared text: %s, %v", mine.HTML, err)
		}

		// The list has no secret, and its id opens nothing.
		week := w.share(n, w.now.Add(time.Hour))
		list, err := w.Links(w.ctx, kim, n.ID)
		if err != nil || len(list) != 2 || list[0].Secret+list[1].Secret != "" {
			t.Fatalf("the links are %+v, %v", list, err)
		}
		w.opens(Link{Secret: l.ID}, false)
		_, err = w.Links(w.ctx, lan, n.ID)
		w.kind(err, errs.NotFound)

		w.kind(w.Unshare(w.ctx, lan, n.ID, l.ID), errs.NotFound)
		other := w.create("Other", "")
		w.kind(w.Unshare(w.ctx, kim, other.ID, l.ID), errs.NotFound)
		if err := w.Unshare(w.ctx, kim, n.ID, l.ID); err != nil {
			t.Fatal(err)
		}
		w.opens(l, false)
		w.opens(week, true)

		for range maxLinks - 1 {
			w.share(n, time.Time{})
		}
		_, err = w.Share(w.ctx, kim, n.ID, time.Time{})
		w.kind(err, errs.Conflict)
		// A link that ended has no place in the number.
		w.now = w.now.Add(2 * time.Hour)
		if list, err := w.Links(w.ctx, kim, n.ID); err != nil || len(list) != maxLinks-1 {
			t.Errorf("there are %d links, %v", len(list), err)
		}
		w.share(n, time.Time{})
	})
}

func TestShareEnds(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("Rank", "one")
		l := w.share(n, time.Time{})

		w.people.closed = kim.User
		w.opens(l, false)
		w.people.closed = 0
		w.opens(l, true)

		// The bin closes a link, and it works again after the way back.
		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		w.opens(l, false)
		_, err := w.Share(w.ctx, kim, n.ID, time.Time{})
		w.kind(err, errs.Conflict)
		if _, err := w.Restore(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		w.opens(l, true)

		if err := w.Delete(w.ctx, kim, n.ID); err != nil {
			t.Fatal(err)
		}
		if err := w.Empty(w.ctx, kim); err != nil {
			t.Fatal(err)
		}
		if n := w.count("access_link"); n != 0 {
			t.Errorf("%d links are left", n)
		}
	})
}

func TestModerate(t *testing.T) {
	each(t, func(w *world) {
		n := w.create("Rank", "bad words")
		note := ref.Of(ref.Note, n.ID)
		_, _, err := w.Copy(w.ctx, note)
		w.kind(err, errs.NotFound) // it is private

		l := w.share(n, time.Time{})
		link := ref.Ref{Kind: SharedKind, Key: l.Secret}
		cards, err := w.Resolve(w.ctx, lan, []ref.Ref{link, note})
		if err != nil || len(cards) != 1 || cards[link].URL != "/n/"+l.Secret {
			t.Errorf("the cards are %+v, %v", cards, err)
		}
		// The secret does not go to the record of the moderators.
		c, text, err := w.Copy(w.ctx, link)
		if err != nil || c.Ref != note || c.Author != kim.User || text != "bad words" || c.URL != "" {
			t.Errorf("the copy is %+v %q, %v", c, text, err)
		}

		act := func(fn func(tx *db.Tx) error) {
			t.Helper()
			if err := w.d.Write(w.ctx, fn); err != nil {
				t.Fatal(err)
			}
		}
		act(func(tx *db.Tx) error { return w.Hide(tx, note, true) })
		w.opens(l, false)
		_, err = w.Share(w.ctx, kim, n.ID, time.Time{})
		w.kind(err, errs.Denied)
		if _, err := w.Get(w.ctx, kim, n.ID); err != nil {
			t.Errorf("the author lost the note: %v", err)
		}
		if html, err := w.Inspect(w.ctx, lan, doc.View{}, note); err != nil || !strings.Contains(html, "bad words") {
			t.Errorf("a moderator sees %q, %v", html, err)
		}
		act(func(tx *db.Tx) error { return w.Hide(tx, note, false) })
		w.opens(l, true)
		act(func(tx *db.Tx) error { return w.Remove(tx, note) })
		w.opens(l, false)
		_, _, err = w.Copy(w.ctx, note)
		w.kind(err, errs.NotFound)
	})
}

// A note on the shelf of a group is open for people without a link.
func TestLent(t *testing.T) {
	each(t, func(w *world) {
		lent := map[ref.Ref]bool{}
		w.opt.Lent = func(_ context.Context, note ref.Ref) (bool, error) { return lent[note], nil }
		w.opt.Withdraw = func(_ *db.Tx, note ref.Ref) error {
			delete(lent, note)
			return nil
		}
		w.create("Secret plan", "")
		n, bin := w.create("Rank", "See [[kernel]] and [[Secret plan]]."), w.create("Old", "")
		if err := w.Delete(w.ctx, kim, bin.ID); err != nil {
			t.Fatal(err)
		}
		list, err := w.Lent(w.ctx, n.ID, bin.ID, 5)
		if err != nil || len(list) != 1 || list[n.ID].Title != "Rank" || list[n.ID].Author.ID != kim.User || list[n.ID].Saved.IsZero() || list[n.ID].HTML != "" {
			t.Fatalf("the notes are %+v, %v", list, err)
		}
		s, err := w.ReadLent(w.ctx, lan, doc.View{}, n.ID)
		if err != nil || !strings.Contains(s.HTML, "/math/concept/kernel") || strings.Contains(s.HTML, "/notes/") || strings.Contains(s.HTML, "<x-") {
			t.Fatalf("the note is %+v, %v", s, err)
		}
		// The people see what the author writes later.
		w.save(n, n.Version, "It is a number.")
		if s, err = w.ReadLent(w.ctx, lan, doc.View{}, n.ID); err != nil || !strings.Contains(s.HTML, "It is a number.") {
			t.Fatalf("the note is %+v, %v", s, err)
		}
		_, err = w.ReadLent(w.ctx, lan, doc.View{}, bin.ID)
		w.kind(err, errs.NotFound)

		note := ref.Of(ref.Note, n.ID)
		_, _, err = w.Copy(w.ctx, note)
		w.kind(err, errs.NotFound) // it is private
		lent[note] = true
		if _, text, err := w.Copy(w.ctx, note); err != nil || text != "It is a number." {
			t.Fatalf("the copy is %q, %v", text, err)
		}
		act := func(fn func(tx *db.Tx) error) {
			t.Helper()
			if err := w.d.Write(w.ctx, fn); err != nil {
				t.Fatal(err)
			}
		}
		act(func(tx *db.Tx) error { return w.Hide(tx, note, true) })
		_, err = w.ReadLent(w.ctx, lan, doc.View{}, n.ID)
		w.kind(err, errs.NotFound)
		if list, err := w.Lent(w.ctx, n.ID); err != nil || len(list) != 0 {
			t.Errorf("a closed note is open: %+v, %v", list, err)
		}
		if _, err := w.Inspect(w.ctx, lan, doc.View{}, note); err != nil {
			t.Errorf("a moderator cannot read it: %v", err)
		}
		act(func(tx *db.Tx) error { return w.Hide(tx, note, false) })
		act(func(tx *db.Tx) error { return w.Remove(tx, note) })
		if lent[note] {
			t.Error("the note is still on the shelf")
		}
	})
}

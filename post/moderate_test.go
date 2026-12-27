package post

import (
	"context"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func (w *world) hide(p id.ID, hide bool) {
	w.t.Helper()
	w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Hide(tx, ref.Of(ref.Post, p), hide) }))
}

// events returns the events after the last call.
func (w *world) events(bus *event.Bus, list *[]event.Event) []event.Event {
	w.t.Helper()
	*list = nil
	w.ok(bus.Drain(w.ctx))
	return *list
}

func TestHide(t *testing.T) {
	each(t, func(w *world) {
		w.follows[lan] = []id.ID{kim}
		root := w.add(kim, Draft{Text: "bad words #knots", Audience: Followers})
		answer := w.add(lan, Draft{Text: "why?", ReplyTo: root.ID})
		quote := w.add(lan, Draft{Text: "look", Quote: root.ID, Audience: Followers})
		var list []event.Event
		bus := event.NewBus(w.d, nil)
		bus.On("test", nil, func(_ context.Context, e event.Event) error { list = append(list, e); return nil })
		w.events(bus, &list)

		w.hide(root.ID, true)
		w.hide(root.ID, true)
		if e := w.events(bus, &list); len(e) != 1 || e[0].Kind != "post.edited" || e[0].Actor != 0 || e[0].Level != access.Private || len(e[0].About) != 1 {
			t.Errorf("the events of Hide are %+v", e)
		}

		// The author sees the post with a mark. The people who could read it see an empty place, and the answers stay.
		mine, err := w.Get(w.ctx, w.as(kim), root.ID)
		w.ok(err)
		if !mine.Hidden || mine.Removed || mine.Text != "bad words #knots" || mine.Audience != Followers {
			t.Errorf("Kim sees %+v", mine)
		}
		_, err = w.Get(w.ctx, w.as(lan), root.ID)
		w.kind(errs.NotFound, err)
		talk, err := w.Talk(w.ctx, w.as(lan), root.ID, 0)
		w.ok(err)
		if !talk.Post.Removed || talk.Post.Text != "" || talk.Post.HTML != "" || talk.Post.Author.ID != 0 {
			t.Errorf("Lan sees the first post %+v", talk.Post)
		}
		w.same(texts(talk.Replies), "why?")
		_, err = w.Talk(w.ctx, w.as(minh), root.ID, 0)
		w.kind(errs.NotFound, err)
		q, err := w.Get(w.ctx, w.as(lan), quote.ID)
		w.ok(err)
		if q.Quote != nil && q.Quote.Text != "" {
			t.Errorf("the quote still has the text %q", q.Quote.Text)
		}

		for _, p := range []id.ID{kim, lan} {
			_, err = w.Create(w.ctx, w.as(p), Draft{Text: "again", ReplyTo: root.ID})
			if e := errs.KindOf(err); err == nil || e != errs.Denied && e != errs.NotFound {
				t.Errorf("the answer of %d gives %v", p, err)
			}
		}

		// The author can change it, and it stays hidden.
		mine, err = w.Edit(w.ctx, w.as(kim), root.ID, Edit{Text: "good words #knots", Version: 1})
		w.ok(err)
		if !mine.Hidden {
			t.Error("the change of the author took the post back")
		}
		w.events(bus, &list)
		w.hide(root.ID, false)
		if e := w.events(bus, &list); len(e) != 1 || e[0].Audience != (access.Audience{Level: access.Space, Space: kim}) {
			t.Errorf("the events of Show are %+v", e)
		}
		got, err := w.Get(w.ctx, w.as(lan), root.ID)
		w.ok(err)
		if got.Hidden || got.Text != "good words #knots" || got.Audience != Followers {
			t.Errorf("Lan sees %+v", got)
		}

		// A hidden answer leaves its place in the talk.
		w.hide(answer.ID, true)
		talk, err = w.Talk(w.ctx, w.as(kim), root.ID, 0)
		w.ok(err)
		for _, p := range talk.Replies {
			if p.Text != "" {
				t.Errorf("Kim sees the hidden answer %+v", p)
			}
		}
		talk, err = w.Talk(w.ctx, w.as(lan), root.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "why?")
	})
}

func TestCopyInspectRemove(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Text: "Which one?", Audience: Followers, Poll: &Ask{[]string{"left", "right"}, 1}})
		card, text, err := w.Copy(w.ctx, ref.Of(ref.Post, p.ID))
		w.ok(err)
		w.same(text, "Which one?\n\n- left\n\n- right")
		if card.Author != kim || card.Title != "Which one?" || card.Ref != ref.Of(ref.Post, p.ID) {
			t.Errorf("the card is %+v", card)
		}
		_, _, err = w.Copy(w.ctx, ref.Of(ref.Post, 99))
		w.kind(errs.NotFound, err)

		w.hide(p.ID, true)
		seen, err := w.Inspect(w.ctx, "en", p.ID)
		w.ok(err)
		if seen.Text != "Which one?" || !seen.Hidden {
			t.Errorf("a moderator sees %+v", seen)
		}

		remove := func(x id.ID) error {
			return w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Remove(tx, ref.Of(ref.Post, x)) })
		}
		w.ok(remove(p.ID))
		w.kind(errs.NotFound, remove(p.ID))
		_, err = w.Get(w.ctx, w.as(kim), p.ID)
		w.kind(errs.NotFound, err)
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			n, err := tx.One[int]("SELECT COUNT(*) FROM post_hidden")
			if n != 0 {
				t.Errorf("post_hidden has %d rows", n)
			}
			return err
		}))
	})
}

// A moderator sees the pictures of a private post only with a report.
func TestPicturesForAModerator(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Audience: Followers, Pictures: []Attach{{w.picture(kim, 50), "a field"}}})
		staff := w.as(minh)
		staff.Staff = true
		open := func(v access.Viewer) error {
			c, err := w.Picture(w.ctx, v, p.ID, 1, false)
			if err == nil {
				w.ok(c.Close())
			}
			return err
		}
		w.kind(errs.NotFound, open(staff))
		looks := false
		w.opt.Looks = func(_ context.Context, _ access.Viewer, object ref.Ref) (bool, error) {
			return looks && object == ref.Of(ref.Post, p.ID), nil
		}
		w.kind(errs.NotFound, open(staff))
		looks = true
		w.ok(open(staff))
		w.kind(errs.NotFound, open(w.as(minh)))
	})
}

func TestMayWrite(t *testing.T) {
	each(t, func(w *world) {
		p := w.add(kim, Draft{Text: "one"})
		w.opt.MayWrite = func(_ context.Context, v access.Viewer) error {
			if v.User == kim {
				return errs.New(errs.Denied, "not now")
			}
			return nil
		}
		w.now = w.now.Add(time.Second)
		_, err := w.Create(w.ctx, w.as(kim), Draft{Text: "two"})
		w.kind(errs.Denied, err)
		_, err = w.Edit(w.ctx, w.as(kim), p.ID, Edit{Text: "two", Version: 1})
		w.kind(errs.Denied, err)
		w.add(lan, Draft{Text: "three"})
		w.ok(w.Delete(w.ctx, w.as(kim), p.ID))
	})
}

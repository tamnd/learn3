package notify

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func TestOffer(t *testing.T) {
	each(t, func(w *world) {
		for i := range 4 {
			w.offered = append(w.offered, News{Actor: lan, Object: ref.Of(ref.Thread, id.ID(200+i))})
		}
		offers := func() {
			t.Helper()
			w.ok(w.offerAll(w.ctx))
		}
		// Nobody gets a question without a wish for it.
		offers()
		w.reads(kim)
		w.reads(minh)

		_, err := w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Questions: {true, Digest, false}}})
		w.ok(err)
		_, err = w.Set(w.ctx, as(minh), Change{Topics: map[Topic]Channel{Questions: {false, NoMail, false}}})
		w.ok(err)
		offers()
		offers()
		page := w.reads(kim, "offered lan *")
		if page.Items[0].Object.Ref != w.offered[0].Object {
			t.Errorf("the line is %+v", page.Items[0])
		}
		w.reads(minh)

		// The next one comes one hour before the quiet hours end, and it is another one. It is in the digest of that morning.
		w.now = time.Date(2027, 1, 3, 5, 59, 0, 0, time.UTC)
		offers()
		w.reads(kim, "offered lan *")
		w.now = w.now.Add(time.Minute)
		offers()
		offers()
		page = w.reads(kim, "offered lan *", "offered lan *")
		if page.Items[0].Object.Ref != w.offered[1].Object {
			t.Errorf("the line is %+v", page.Items[0])
		}
		w.now = w.now.Add(time.Hour)
		w.ok(w.post(w.ctx))
		if list := w.box.Take(); len(list) != 1 || !strings.Contains(list[0].Text, "- You can perhaps answer this question: The "+w.offered[1].Object.String()+"\n") || strings.Contains(list[0].Text, "@lan") {
			t.Errorf("the letters are %+v", list)
		}

		// A day without a new question gives nothing, and a question of that day comes later.
		had := slices.Clone(w.offered[:2])
		w.offered = had
		w.now = w.now.AddDate(0, 0, 1)
		offers()
		w.reads(kim, "offered lan *", "offered lan *")
		w.offered = append(w.offered, News{Actor: minh, Object: ref.Of(ref.Thread, id.ID(300))})
		w.now = w.now.Add(5 * time.Hour)
		offers()
		w.reads(kim, "offered minh *", "offered lan *", "offered lan *")

		// A person who left the site stops nothing.
		w.left = []id.ID{kim}
		w.now = w.now.AddDate(0, 0, 1)
		offers()
	})
}

func TestNoOffer(t *testing.T) {
	each(t, func(w *world) {
		w.opt.Offer = nil
		x, err := w.Settings(w.ctx, as(kim))
		w.ok(err)
		if _, ok := x.Topics[Questions]; ok || slices.Contains(w.Topics(), Questions) || len(w.Topics()) != len(Topics())-1 {
			t.Errorf("the topics are %v and %v", x.Topics, w.Topics())
		}
		for _, j := range w.Jobs() {
			if j.Name == "notify.offer" {
				t.Error("there is a job without questions")
			}
		}
		_, err = w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Questions: {true, NoMail, false}}})
		w.kind(errs.Invalid, err)
		_, err = w.Set(w.ctx, access.Viewer{User: kim}, Change{Topics: x.Topics})
		w.ok(err)
	})
}

func TestOfferDue(t *testing.T) {
	at := func(s string) time.Time {
		x, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	night := Settings{QuietFrom: 22, QuietTo: 7}
	for _, c := range []struct {
		x         Settings
		now, want string
	}{
		{night, "2027-01-02T06:00:00Z", "2027-01-02T06:00:00Z"},
		{night, "2027-01-02T05:59:00Z", "2027-01-01T06:00:00Z"},
		{night, "2027-01-02T23:00:00Z", "2027-01-02T06:00:00Z"},
		{Settings{QuietFrom: 20, QuietTo: 0}, "2027-01-02T12:00:00Z", "2027-01-01T23:00:00Z"},
		{Settings{QuietFrom: 20, QuietTo: 0}, "2027-01-02T23:30:00Z", "2027-01-02T23:00:00Z"},
		{Settings{QuietFrom: 22, QuietTo: 7, Zone: "Asia/Ho_Chi_Minh"}, "2027-01-02T22:00:00Z", "2027-01-01T23:00:00Z"},
		{Settings{QuietFrom: 22, QuietTo: 7, Zone: "Asia/Ho_Chi_Minh"}, "2027-01-02T23:00:00Z", "2027-01-02T23:00:00Z"},
	} {
		if got := c.x.offerDue(at(c.now)); !got.Equal(at(c.want)) {
			t.Errorf("%+v at %s: it is due at %v, want %s", c.x, c.now, got.UTC(), c.want)
		}
	}
}

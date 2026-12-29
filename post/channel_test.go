package post

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
)

const (
	circle   id.ID = 100 // a group
	board    id.ID = 200 // its channel for news
	backroom id.ID = 201 // another channel for news
)

var (
	reader = ChannelRights{Read: true}
	member = ChannelRights{Read: true, Write: true}
	chief  = ChannelRights{Read: true, Write: true, Start: true, Delete: true}
)

// news is a set of channels for the tests.
type news struct {
	*world
	rights    map[[2]id.ID]ChannelRights
	aud       map[id.ID]access.Audience
	meanwhile func() // it runs once, after the next look at a channel
}

// withNews makes a group where Kim runs the news, and Lan and Minh are members. Thu is outside.
func withNews(w *world) *news {
	n := &news{world: w, aud: map[id.ID]access.Audience{board: access.In(circle), backroom: access.In(circle)}}
	n.rights = map[[2]id.ID]ChannelRights{{board, kim}: chief, {board, lan}: member, {board, minh}: reader, {backroom, kim}: chief, {backroom, minh}: reader}
	w.opt.Channels = func(_ context.Context, v access.Viewer, channel id.ID) (Channel, error) {
		c := Channel{ID: channel, Name: "News", Audience: n.aud[channel], Rights: n.rights[[2]id.ID{channel, v.User}]}
		if fn := n.meanwhile; fn != nil {
			n.meanwhile = nil
			fn()
		}
		return c, nil
	}
	return n
}

// in returns a viewer who is in the group.
func (n *news) in(p id.ID) access.Viewer {
	v := n.as(p)
	v.Spaces = append(v.Spaces, circle)
	return v
}

func (n *news) post(p id.ID, d Draft) Post {
	n.t.Helper()
	n.now = n.now.Add(time.Second)
	out, err := n.Create(n.ctx, n.in(p), d)
	n.ok(err)
	return out
}

func (n *news) page(v access.Viewer) string {
	n.t.Helper()
	_, p, err := n.News(n.ctx, v, board, 0)
	n.ok(err)
	return texts(p.Posts)
}

func (n *news) shift(channel id.ID, to access.Audience) {
	n.t.Helper()
	n.aud[channel] = to
	n.ok(n.d.Write(n.ctx, func(tx *db.Tx) error { return n.Shift(tx, channel, to) }))
}

func TestNews(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		first := n.post(kim, Draft{Text: "Exam on Friday", Channel: board, Audience: Everybody})
		if first.Audience != Group || first.Channel != board || first.Place == nil || first.Place.Name != "News" || *first.May != (May{true, true, true}) {
			t.Fatalf("the post is %+v", first)
		}
		answer := n.post(lan, Draft{Text: "Which room?", ReplyTo: first.ID})
		if answer.Audience != Group || answer.Channel != board || *answer.May != (May{true, true, true}) {
			t.Fatalf("the reply is %+v", answer)
		}
		n.post(kim, Draft{Text: "Room 2", ReplyTo: answer.ID})
		n.post(kim, Draft{Text: "Bring a pen", Channel: board})
		w.add(kim, Draft{Text: "My own"})

		// Who can write what.
		for _, d := range []struct {
			who   id.ID
			draft Draft
			want  errs.Kind
		}{
			{lan, Draft{Text: "x", Channel: board}, errs.Denied},
			{minh, Draft{Text: "x", Channel: board}, errs.Denied},
			{minh, Draft{Text: "x", ReplyTo: first.ID}, errs.Denied},
			{thu, Draft{Text: "x", Channel: board}, errs.NotFound},
			{thu, Draft{Text: "x", ReplyTo: first.ID}, errs.NotFound},
			{lan, Draft{Text: "x", Channel: backroom}, errs.NotFound},
			{kim, Draft{Text: "x", Channel: 999}, errs.NotFound},
		} {
			_, err := w.Create(w.ctx, w.as(d.who), d.draft)
			w.kind(d.want, err)
		}

		// The page of the channel has the posts, and the talk has the replies.
		w.same(n.page(n.in(minh)), "Bring a pen,Exam on Friday")
		_, _, err := w.News(w.ctx, w.as(thu), board, 0)
		w.kind(errs.NotFound, err)
		talk, err := w.Talk(w.ctx, n.in(minh), first.ID, 0)
		w.ok(err)
		w.same(texts(append([]Post{talk.Post}, talk.Replies...)), "Exam on Friday,Which room?,Room 2")
		if *talk.Post.May != (May{}) || *talk.Replies[0].May != (May{}) {
			t.Fatalf("a reader may %+v and %+v", talk.Post.May, talk.Replies[0].May)
		}
		_, err = w.Talk(w.ctx, w.as(thu), first.ID, 0)
		w.kind(errs.NotFound, err)

		// The members get the news in their timeline, between the posts of the people whom they follow. No other timeline has them.
		w.follows[lan] = []id.ID{kim}
		timeline := func(v access.Viewer) string {
			p, err := w.Following(w.ctx, v, 0)
			w.ok(err)
			return texts(p.Posts)
		}
		w.same(timeline(n.in(lan)), "My own,Bring a pen,Exam on Friday")
		w.same(timeline(n.in(minh)), "Bring a pen,Exam on Friday")
		w.same(timeline(w.as(minh)), "")
		w.same(timeline(n.in(kim)), "My own,Bring a pen,Exam on Friday")
		w.muted[minh] = []id.ID{kim}
		w.same(timeline(n.in(minh)), "")
		delete(w.muted, minh)
		of, err := w.Of(w.ctx, n.in(lan), kim, 0)
		w.ok(err)
		w.same(texts(of.Posts), "My own")
		by, err := w.By(w.ctx, n.in(lan), []id.ID{kim}, 0)
		w.ok(err)
		w.same(texts(by.Posts), "My own")
		public, err := w.Public(w.ctx, n.in(lan), 0)
		w.ok(err)
		w.same(texts(public.Posts), "My own")

		// A quote in another place shows the text only to the people of the channel.
		quote := n.post(lan, Draft{Text: "Look", Quote: first.ID})
		for _, v := range []access.Viewer{n.in(thu), w.as(thu)} {
			p, err := w.Get(w.ctx, v, quote.ID)
			w.ok(err)
			if in := v.Member(circle); p.Quote.Hidden == in {
				t.Fatalf("for a member %v the quote is %+v", in, p.Quote)
			}
		}
	})
}

// A person who looks after the channel can delete the posts of others, and a person who left reads nothing, not even their own post.
func TestNewsRights(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		first := n.post(kim, Draft{Text: "Exam on Friday", Channel: board})
		answer := n.post(lan, Draft{Text: "Oh no", ReplyTo: first.ID})
		w.kind(errs.Denied, w.Delete(w.ctx, n.in(lan), first.ID))
		w.kind(errs.NotFound, w.Delete(w.ctx, w.as(thu), first.ID))

		// Lan blocked Kim. Kim still sees the reply, because Kim looks after the channel. Lan does not see the talk.
		w.blocked[lan] = []id.ID{kim}
		talk, err := w.Talk(w.ctx, n.in(kim), first.ID, 0)
		w.ok(err)
		w.same(texts(talk.Replies), "Oh no")
		_, err = w.Talk(w.ctx, n.in(lan), first.ID, 0)
		w.kind(errs.NotFound, err)
		w.same(n.page(n.in(lan)), "")
		w.ok(w.Delete(w.ctx, n.in(kim), answer.ID))
		delete(w.blocked, lan)

		answer = n.post(lan, Draft{Text: "Sorry", ReplyTo: first.ID})
		n.rights[[2]id.ID{board, lan}] = reader
		_, err = w.Edit(w.ctx, n.in(lan), answer.ID, Edit{Text: "x", Version: 1})
		w.kind(errs.Denied, err)
		delete(n.rights, [2]id.ID{board, lan})
		_, err = w.Get(w.ctx, w.as(lan), answer.ID)
		w.kind(errs.NotFound, err)
		_, err = w.Talk(w.ctx, w.as(lan), answer.ID, 0)
		w.kind(errs.NotFound, err)
		found, err := w.Found(w.ctx, w.as(lan), func(context.Context, access.Viewer, id.ID) ([]id.ID, id.ID, error) { return []id.ID{answer.ID}, 0, nil }, 0)
		w.ok(err)
		w.same(texts(found.Posts), "")

		// The export of Lan has the reply, and a moderator can still look at it.
		seen, err := w.Inspect(w.ctx, "en", answer.ID)
		w.ok(err)
		if seen.Text != "Sorry" || seen.Audience != Group || seen.Channel != board {
			t.Fatalf("a moderator sees %+v", seen)
		}
	})
}

// A moderator of the site hides a post in a channel. Only its author still sees it there.
func TestHideNews(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		n.rights[[2]id.ID{board, lan}] = chief
		p := n.post(kim, Draft{Text: "Buy my book", Channel: board})
		w.hide(p.ID, true)
		w.same(n.page(n.in(lan)), "")
		w.same(n.page(n.in(kim)), "Buy my book")
		_, err := w.Get(w.ctx, n.in(lan), p.ID)
		w.kind(errs.NotFound, err)
		got, err := w.Get(w.ctx, n.in(kim), p.ID)
		w.ok(err)
		if !got.Hidden || got.Audience != Group || got.May.Answer {
			t.Fatalf("the author sees %+v", got)
		}
		// The channel closes, and then the post comes back. Its audience is the new one.
		n.shift(board, access.In(board))
		w.hide(p.ID, false)
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			aud, err := tx.One[access.Audience]("SELECT aud, aud_id FROM post_post WHERE id = ?", p.ID)
			if aud != access.In(board) {
				t.Errorf("the audience is %+v", aud)
			}
			return err
		}))
	})
}

func TestShift(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		first := n.post(kim, Draft{Text: "Exam on #rank", Channel: board})
		n.post(lan, Draft{Text: "Oh no", ReplyTo: first.ID})
		poll := n.post(kim, Draft{Text: "When?", Channel: board, Poll: &Ask{[]string{"now", "later"}, 1}})
		_, err := w.Vote(w.ctx, n.in(minh), poll.ID, 1)
		w.ok(err)
		_, err = w.Edit(w.ctx, n.in(kim), poll.ID, Edit{Text: "When, please?", Version: 1})
		w.ok(err)
		n.post(kim, Draft{Text: "Coffee", Channel: backroom})

		var list []event.Event
		bus := event.NewBus(w.d, slog.New(slog.DiscardHandler))
		w.Subscribe(bus)
		bus.On("test", []string{"post.created", "post.edited", "post.deleted"}, func(_ context.Context, e event.Event) error {
			list = append(list, e)
			return nil
		})
		w.events(bus, &list)

		// The channel closes: the timeline has the news only for the people in it, and other features hear about each post.
		n.shift(board, access.In(board))
		got, err := w.Following(w.ctx, n.in(minh), 0)
		w.ok(err)
		w.same(texts(got.Posts), "Coffee")
		in := n.in(minh)
		in.Spaces = append(in.Spaces, board)
		got, err = w.Following(w.ctx, in, 0)
		w.ok(err)
		w.same(texts(got.Posts), "Coffee,When, please?,Exam on #rank")
		es := w.events(bus, &list)
		if len(es) != 3 || slices.ContainsFunc(es, func(e event.Event) bool {
			return e.Kind != "post.edited" || e.Actor != 0 || e.Audience != access.In(board)
		}) || len(es[0].About) != 1 {
			t.Fatalf("the events are %+v", es)
		}

		// The channel is deleted: nobody reads it at once, and then nothing of it is left.
		n.shift(board, access.Audience{})
		got, err = w.Following(w.ctx, in, 0)
		w.ok(err)
		w.same(texts(got.Posts), "Coffee")
		if es = w.events(bus, &list); len(es) != 3 || es[2].Kind != "post.deleted" {
			t.Fatalf("the events are %+v", es)
		}
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) error {
			for table, want := range map[string]int{"post_post": 1, "post_version": 0, "post_poll": 0, "post_choice": 0, "post_vote": 0} {
				n, err := tx.One[int]("SELECT COUNT(*) FROM " + table)
				if err != nil {
					return err
				}
				if n != want {
					t.Errorf("%s has %d rows, want %d", table, n, want)
				}
			}
			return nil
		}))
	})
}

// A person quotes news in their own post, and later the channel closes and goes away. The quote then shows nothing of the news to a person who cannot read the channel any more.
func TestQuoteOfClosedNews(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		first := n.post(kim, Draft{Text: "Exam on Friday", Channel: board})
		quote := n.post(lan, Draft{Text: "Look", Quote: first.ID, Audience: Everybody})
		still := n.in(minh)
		still.Spaces = append(still.Spaces, board)
		sees := func(v access.Viewer, want string) {
			t.Helper()
			p, err := w.Get(w.ctx, v, quote.ID)
			w.ok(err)
			if p.Text != "Look" || p.Quote == nil || p.Quote.Text != want || p.Quote.Hidden != (want == "") {
				t.Errorf("the post is %q with the quote %+v, want %q", p.Text, p.Quote, want)
			}
		}
		sees(n.in(minh), "Exam on Friday")
		n.shift(board, access.In(board))
		sees(n.in(minh), "")
		sees(still, "Exam on Friday")
		n.shift(board, access.Audience{})
		sees(still, "")
	})
}

// A channel closes or goes away while a person writes. The new post must not get the old audience.
func TestShiftWhileWriting(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		n.meanwhile = func() { n.shift(board, access.In(board)) }
		_, err := w.Create(w.ctx, n.in(kim), Draft{Text: "Exam", Channel: board})
		w.kind(errs.Conflict, err)
		p := n.post(kim, Draft{Text: "Exam", Channel: board})
		n.meanwhile = func() { n.shift(board, access.Audience{}) }
		_, err = w.Create(w.ctx, n.in(lan), Draft{Text: "Where?", ReplyTo: p.ID})
		w.kind(errs.Conflict, err)
	})
}

// The limits for new accounts are not for channels, and the posts there do not count.
func TestNewcomersInAChannel(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		w.many = true
		w.new = Newcomers{Days: 3, Stayed: 3, Posts: 1, Replies: 1}
		an := id.At(w.now)
		n.rights[[2]id.ID{board, an}] = chief
		first := n.post(an, Draft{Text: "one", Channel: board})
		for range 3 {
			n.post(an, Draft{Text: "more", Channel: board})
			n.post(an, Draft{Text: "a reply", ReplyTo: first.ID})
		}
		n.post(an, Draft{Text: "my own"})
		_, err := w.Create(w.ctx, w.as(an), Draft{Text: "my own"})
		w.kind(errs.TooMany, err)
		// They stayed up, but the account is as new as before.
		w.now = w.now.Add(5 * day)
		n.post(an, Draft{Text: "my own"})
		_, err = w.Create(w.ctx, w.as(an), Draft{Text: "my own"})
		w.kind(errs.TooMany, err)
	})
}

// A page of the timeline has the newest posts of both kinds, and the next page goes on after them.
func TestNewsPages(t *testing.T) {
	each(t, func(w *world) {
		n := withNews(w)
		for range pageSize {
			n.post(kim, Draft{Text: "n", Channel: board})
			w.add(kim, Draft{Text: "p"})
		}
		var all []Post
		var before id.ID
		for {
			p, err := w.Following(w.ctx, n.in(kim), before)
			w.ok(err)
			all = append(all, p.Posts...)
			if before = p.Next; before == 0 {
				break
			}
		}
		w.same(texts(all), strings.TrimSuffix(strings.Repeat("p,n,", pageSize), ","))
		_, p, err := w.News(w.ctx, n.in(kim), board, all[pageSize].ID)
		w.ok(err)
		if len(p.Posts) != pageSize/2-1 && len(p.Posts) != pageSize/2 {
			t.Fatalf("the page has %d posts", len(p.Posts))
		}
	})
}

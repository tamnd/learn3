package notify

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/webpush"
	"github.com/tamnd/learn3/webpush/pushtest"
)

// signs opens a session of a person and turns on push messages in it.
func (w *world) signs(p, session id.ID, browser string) (access.Viewer, webpush.Subscription) {
	w.t.Helper()
	w.signed[session] = browser
	v := access.Viewer{User: p, Session: session, Lang: w.lang[p]}
	sub := pushtest.Browser(w.t, fmt.Sprintf("%d", session))
	w.ok(w.AddDevice(w.ctx, v, sub))
	return v, sub
}

// gets checks the messages that went out. Each one is "the end of the address: title | body | address of the page".
func (w *world) gets(want ...string) []webpush.Message {
	w.t.Helper()
	list := w.phones.Take()
	got := []string{}
	for _, m := range list {
		var n note
		w.ok(json.Unmarshal(m.Body, &n))
		text := m.To.Endpoint[strings.LastIndex(m.To.Endpoint, "/")+1:] + ": " + n.Title + " | " + n.Body + " | " + n.URL
		got = append(got, text)
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("the messages are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	return list
}

func (w *world) devices(v access.Viewer, want ...string) []Device {
	w.t.Helper()
	list, err := w.Devices(w.ctx, v)
	w.ok(err)
	got := []string{}
	for _, d := range list {
		text := d.Name
		if d.Here {
			text += " *"
		}
		got = append(got, text)
	}
	if !slices.Equal(got, want) {
		w.t.Fatalf("the devices are %q, want %q", got, want)
	}
	return list
}

func TestPush(t *testing.T) {
	each(t, func(w *world) {
		about := "The " + question.String()
		w.tells(Answered, lan, question)
		w.gets() // Kim has no device

		w.signs(kim, 7, "Firefox on Linux")
		first := w.gets("7: Push notifications are on | News from Study room comes to this device. | /notifications")
		w.signs(kim, 8, "Safari on iPhone")
		w.gets("8: Push notifications are on | News from Study room comes to this device. | /notifications")

		// The new answer is one line with the old one, that Kim did not see.
		w.tells(Answered, minh, question)
		two := w.gets("8: @minh and @lan answered your question | "+about+" | /"+question.Key, "7: @minh and @lan answered your question | "+about+" | /"+question.Key)
		if two[0].Topic != two[1].Topic || two[0].Topic == first[0].Topic || two[0].TTL != pushTime || two[0].Key.Public() != first[0].Key.Public() {
			t.Errorf("the messages are %+v", two)
		}
		w.ok(w.pushAll(w.ctx))
		w.gets() // nothing goes out two times

		// Kim's thanks and followers are in the list, but not on the phone. Such things of another person are not for Kim.
		w.tells(Helped, lan, ref.Ref{})
		w.tells(Followed, lan, ref.Ref{})
		w.ok(w.tell(w.ctx, News{Person: lan, What: Answered, Actor: minh, About: question, Object: ref.Of(ref.Comment, 77)}, w.now))
		w.gets()

		// A text of a post is not on a locked phone, and a decision leads to the list.
		_, err := w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Followers: {false, NoMail, true}, Tags: {true, NoMail, true}}})
		w.ok(err)
		w.ok(w.RemoveDevice(w.ctx, as(kim), w.devices(as(kim), "Safari on iPhone", "Firefox on Linux")[0].ID))
		post := ref.Of(ref.Post, 55)
		w.ok(w.tell(w.ctx, News{Person: kim, What: Quoted, Actor: an, About: post, Object: ref.Of(ref.Post, 56)}, w.now))
		w.ok(w.tell(w.ctx, News{Person: kim, What: Followed, Actor: an, Object: ref.Of(ref.User, an)}, w.now))
		w.ok(w.tell(w.ctx, News{Person: kim, What: Tagged, About: ref.Ref{Kind: ref.Tag, Key: "proofs"}, Object: post}, w.now))
		w.ok(w.tell(w.ctx, News{Person: kim, What: Acted, Object: ref.Of(ref.Post, 57)}, w.now))
		w.gets(
			"7: @an quoted your post |  | /"+ref.Of(ref.Post, 56).Key,
			"7: @an and @lan started to follow you |  | "+URL,
			"7: There are new texts about The tag:proofs |  | /proofs",
			"7: A moderator made a decision about you or a text of yours |  | /notifications",
		)
	})
}

func TestPushWaits(t *testing.T) {
	each(t, func(w *world) {
		w.lang[kim] = "vi"
		w.signs(kim, 7, "Firefox")
		w.gets("7: Đã bật thông báo đẩy | Tin mới từ Study room sẽ đến thiết bị này. | /notifications")
		other := ref.Of(ref.Thread, 200)

		// In the quiet hours nothing goes out.
		w.now = w.now.Add(13 * time.Hour)
		w.tells(Answered, lan, question)
		w.tells(Answered, minh, other)
		w.ok(w.pushAll(w.ctx))
		w.gets()
		// Kim is awake and reads one of them.
		_, err := w.Visit(w.ctx, as(kim), other.Key)
		w.ok(err)
		w.now = w.now.Add(8*time.Hour - time.Minute)
		w.ok(w.pushAll(w.ctx))
		w.gets()
		w.now = w.now.Add(time.Minute)
		w.ok(w.pushAll(w.ctx))
		w.gets("7: @lan đã trả lời câu hỏi của bạn | The " + question.String() + " | /" + ref.Of(ref.Comment, 1001).Key)
		w.ok(w.pushAll(w.ctx))
		w.gets()

		// Many things of one night are one message.
		w.now = w.now.Add(16 * time.Hour)
		for i := range 4 {
			w.tells(Answered, lan, ref.Of(ref.Thread, id.ID(300+i)))
		}
		w.now = w.now.Add(8 * time.Hour)
		w.ok(w.pushAll(w.ctx))
		w.gets("7: 4 thông báo mới |  | /notifications")

		// What Kim switches off before the morning does not go out.
		w.now = w.now.Add(16 * time.Hour)
		w.tells(Answered, lan, question)
		_, err = w.Set(w.ctx, as(kim), Change{Topics: map[Topic]Channel{Replies: {true, NoMail, false}}})
		w.ok(err)
		w.now = w.now.Add(8 * time.Hour)
		w.ok(w.pushAll(w.ctx))
		w.gets()

		// An event that is old by now rings no phone.
		w.ok(w.tell(w.ctx, News{Person: kim, What: Reviewed, Actor: lan, About: question, Object: ref.Of(ref.Comment, 9), More: "correct"}, w.now.Add(-oldNews-time.Hour)))
		w.gets()
	})
}

func TestDevices(t *testing.T) {
	each(t, func(w *world) {
		v, sub := w.signs(kim, 7, "Firefox on Linux")
		other, _ := w.signs(kim, 8, "")
		w.signs(lan, 9, "Edge on Windows")
		w.phones.Take()
		w.devices(v, "", "Firefox on Linux *")
		list := w.devices(other, " *", "Firefox on Linux")

		// Only the person can take a device away.
		w.ok(w.RemoveDevice(w.ctx, as(lan), list[0].ID))
		w.devices(as(kim), "", "Firefox on Linux")
		w.ok(w.RemoveDevice(w.ctx, v, list[0].ID))
		w.devices(as(kim), "Firefox on Linux")

		// A browser where Kim signed out gets nothing. It comes back when Kim signs in there, and not for another person.
		delete(w.signed, 7)
		w.devices(as(kim))
		w.tells(Answered, lan, question)
		w.gets()
		w.signed[10], w.signed[11] = "Firefox on Linux", "Firefox on Linux"
		w.kind(errs.NotFound, w.KeepDevice(w.ctx, access.Viewer{User: lan, Session: 10}, sub.Endpoint))
		w.kind(errs.NotFound, w.KeepDevice(w.ctx, access.Viewer{User: kim, Session: 11}, "https://push.example/unknown"))
		v.Session = 11
		w.ok(w.KeepDevice(w.ctx, v, sub.Endpoint))
		w.ok(w.KeepDevice(w.ctx, v, sub.Endpoint))
		w.devices(v, "Firefox on Linux *")
		w.tells(Answered, minh, question)
		w.gets("7: @minh and @lan answered your question | The " + question.String() + " | /" + question.Key)

		// When Lan agrees in the same browser, it is a device of Lan and not of Kim.
		w.ok(w.AddDevice(w.ctx, access.Viewer{User: lan, Session: 10}, sub))
		w.devices(as(kim))
		w.devices(access.Viewer{User: lan, Session: 10}, "Firefox on Linux *", "Edge on Windows")
		w.phones.Take()

		// A subscription that ended is forgotten.
		v, sub = w.signs(kim, 12, "Chrome")
		w.phones.Take()
		w.phones.End(sub)
		w.tells(Answered, an, question)
		w.gets()
		w.devices(v)

		// The oldest devices make place.
		for i := range mostDevices + 2 {
			w.signs(kim, id.ID(100+i), fmt.Sprint(i))
		}
		if list, err := w.Devices(w.ctx, as(kim)); err != nil || len(list) != mostDevices || list[mostDevices-1].Name != "2" {
			t.Errorf("Kim has %d devices, %v", len(list), err)
		}

		// After some months, only the ones of open sessions stay.
		delete(w.signed, 105)
		w.now = w.now.Add(keepDevices + time.Hour)
		w.signs(kim, 200, "new")
		delete(w.signed, 200)
		w.ok(w.clean(w.ctx))
		n := 0
		w.ok(w.d.Read(w.ctx, func(tx *db.Tx) (err error) {
			n, err = tx.One[int]("SELECT COUNT(*) FROM notify_device WHERE person = ?", kim)
			return err
		}))
		if n != mostDevices-1 {
			t.Errorf("%d devices are left", n)
		}

		w.kind(errs.SignIn, w.AddDevice(w.ctx, access.Viewer{}, sub))
		w.kind(errs.Denied, w.AddDevice(w.ctx, as(kim), sub))
		sub.Endpoint = "http://push.example/1"
		w.kind(errs.Invalid, w.AddDevice(w.ctx, v, sub))
		sub.Endpoint = "https://push.example/1"
		w.kind(errs.Invalid, w.AddDevice(w.ctx, v, sub))
	})
}

func TestPushProblems(t *testing.T) {
	each(t, func(w *world) {
		key, err := w.PushKey(w.ctx)
		w.ok(err)
		if again, err := w.PushKey(w.ctx); err != nil || again != key || len(key) != 87 {
			t.Errorf("the key is %q and then %q, %v", key, again, err)
		}
		v, _ := w.signs(kim, 7, "Firefox")
		w.phones.Take()

		// When the site cannot find the sessions, the message waits, and the news is in the list.
		open := w.signed
		w.signed = nil
		if err := w.tell(w.ctx, News{Person: kim, What: Answered, Actor: lan, About: question, Object: ref.Of(ref.Comment, 1)}, w.now); err == nil {
			t.Error("the problem is lost")
		}
		if w.pushAll(w.ctx) == nil {
			t.Error("the problem is lost in the job")
		}
		w.signed = open
		w.ok(w.pushAll(w.ctx))
		w.gets("7: @lan answered your question | The " + question.String() + " | /" + ref.Of(ref.Comment, 1).Key)

		// A site without a sender has no push messages.
		w.opt.Push = nil
		w.tells(Answered, lan, question)
		if _, err := w.PushKey(w.ctx); err == nil {
			t.Error("the site has a key for nothing")
		}
		w.kind(errs.Off, w.AddDevice(w.ctx, v, pushtest.Browser(t, "x")))
		w.devices(v)
		w.ok(w.clean(w.ctx))
		w.opt.Push = &w.phones
		w.ok(w.pushAll(w.ctx))
		w.gets()

		// A person who left gets nothing.
		w.tells(Answered, minh, ref.Of(ref.Thread, 5))
		w.phones.Take()
		w.now = w.now.Add(13 * time.Hour)
		w.tells(Answered, minh, ref.Of(ref.Thread, 6))
		w.left = append(w.left, kim)
		w.now = w.now.Add(10 * time.Hour)
		w.ok(w.pushAll(w.ctx))
		w.gets()
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Erase(tx, kim) }))
		if list, _, err := w.open(w.ctx, kim); err != nil || len(list) != 0 {
			t.Errorf("%d devices are left, %v", len(list), err)
		}
	})
}

// A queue that takes no more messages must not lose or double a line on the page.
func TestPushFullQueue(t *testing.T) {
	each(t, func(w *world) {
		w.signs(kim, 7, "Firefox")
		w.phones.Take()
		w.opt.Push = webpush.NewQueue(&w.phones, nil)
		w.ok(w.opt.Push.(*webpush.Queue).Close(w.ctx))
		err := w.tell(w.ctx, News{Person: kim, What: Answered, Actor: lan, About: question, Object: ref.Of(ref.Comment, 1)}, w.now)
		if !errors.Is(err, webpush.ErrFull) {
			t.Errorf("the problem is %v", err)
		}
		// The event comes again, and the news is there one time.
		w.ok(w.tell(w.ctx, News{Person: kim, What: Answered, Actor: lan, About: question, Object: ref.Of(ref.Comment, 1)}, w.now))
		w.reads(kim, "answered lan *")
	})
}

// TestPushOfChat waits a moment, because the person perhaps reads the message on an open page.
func TestPushOfChat(t *testing.T) {
	each(t, func(w *world) {
		w.signs(kim, 7, "Firefox")
		w.gets("7: Push notifications are on | News from Study room comes to this device. | /notifications")
		topic := ref.Of(ref.Topic, id.ID(200))
		says := func(m id.ID) {
			t.Helper()
			w.ok(w.tell(w.ctx, News{Person: kim, What: Replied, Actor: lan, About: topic, Object: ref.Of(ref.Message, m), Wait: true}, w.now))
			w.gets()
		}
		says(11)
		w.ok(w.d.Write(w.ctx, func(tx *db.Tx) error { return w.Passed(tx, kim, map[ref.Ref]id.ID{topic: 11}) }))
		w.ok(w.pushAll(w.ctx))
		w.gets()
		says(12)
		w.ok(w.pushAll(w.ctx))
		w.gets("7: @lan replied to you | The " + topic.String() + " | /" + ref.Of(ref.Message, id.ID(12)).Key)
	})
}

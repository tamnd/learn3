package full_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/ui/uitest"
	"github.com/tamnd/learn3/webpush"
	"github.com/tamnd/learn3/webpush/pushtest"
)

// hears lets the events of the last forms come to the notifications.
func hears(t *testing.T, site *full.Site) {
	t.Helper()
	if err := site.App.Bus().Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// Somebody answers, quotes, follows and thanks a person. The bell counts it, and the list says it one time.
func TestNotifications(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		visitor.Open("/feed").Misses("Notifications")
		visitor.Open("/notifications").Sees("Password")
		kim.Open("/notifications").Is(200).Sees("Nothing yet.").Misses("new thing")

		kim.Open("/threads/new").Press("Ask", "title", "Is zero even?").Is(200)
		question, _, _ := strings.Cut(kim.URL, "?")
		lan.Open(question).Press("Answer", "text", "Yes, @kim, it is two times zero.").Is(200)
		answer := lan.URL
		hears(t, site)
		kim.Open("/feed").Sees("1 new thing")
		minh.Open(question).Press("Answer", "text", "Yes.").Is(200)
		hears(t, site)
		kim.Open("/feed").Sees("2 new things")
		lan.Open("/notifications").Sees("Nothing yet.")
		kim.Open("/notifications").Sees("Minh and Lan answered your question", "Is zero even?", "new").Misses("mentioned you", "new thing")
		kim.Open("/notifications").Sees("Minh and Lan answered your question").ClickOn("Minh and Lan answered your question").Is(200).Sees("two times zero")

		// The answer helped, and it solved the question. A person who opens a thing has seen the news about it.
		kim.Open(question).PressIn("two times zero", "This helped me").Is(200)
		kim.Open(question).PressIn("two times zero", "This is the answer").Is(200)
		minh.Open("/@lan").Press("Follow").Is(200)
		hears(t, site)
		lan.Open("/feed").Sees("3 new things")
		lan.Open(question).Sees("2 new things") // this page is the one of the question, where the answer is marked
		lan.Open("/notifications").Sees("Kim marked your answer as the solution", "Your text helped Kim", "Minh started to follow you")
		lan.ClickOn("Minh started to follow you").Is(200).Sees("@minh")

		// A post, a reply and a quote.
		kim.Open("/feed").Press("Post", "text", "Hello @lan and @nobody").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Kim mentioned you", "Hello @lan")
		lan.ClickOn("Kim mentioned you").Is(200).Press("Reply", "text", "Good morning.").Is(200)
		hears(t, site)
		kim.Open("/notifications").Sees("Lan replied to you")

		// What a person deleted is in no list, and neither is a person whom somebody muted.
		lan.Open(answer).ClickIn("two times zero", "Delete").Press("Delete").Is(200)
		hears(t, site)
		kim.Open("/notifications").Sees("Minh answered your question").Misses("Minh and Lan")
		kim.Open("/@minh").Press("Mute").Is(200)
		kim.Open("/notifications").Misses("Minh")

		kim.Press("Use", "lang", "vi").Open("/notifications").Is(200).Sees("Thông báo", "Lan đã trả lời bạn")
	})
}

// A check of a proof, a report and a decision of a moderator come to the right people.
func TestNewsOfProofsAndReports(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		const exercise = "/math/item/exr:meet"
		lan.Open(exercise).Press("Compare with the solution", "text", myProof).Press("Right in part").Click("Ask other people to check it").Press("Give it to the readers").Is(200)
		proof, _, _ := strings.Cut(strings.TrimPrefix(lan.URL, url), "?")
		for _, b := range []*uitest.Browser{kim, minh} {
			b.Open(exercise).Press("I did it on paper").Press("Right").Is(200)
		}
		minh.Open(proof+"/check").Press("Send the check", "verdict", "correct").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Minh checked your proof", "Find the point").Misses("Your readers")
		kim.Open(proof+"/check").Press("Send the check", "verdict", "wrong", "text", "The sign is wrong.").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Kim checked your proof", "Your readers do not agree about your proof")
		minh.Open("/notifications").Misses("Other readers")

		// The author decides, and both readers hear it.
		lan.Open(proof).PressIn("The sign is wrong.", "I agree").Is(200)
		hears(t, site)
		kim.Open("/notifications").Sees("Lan agrees with your check")
		minh.Open("/notifications").Sees("Other readers have another opinion than your check")
		lan.Open("/notifications").Misses("Your readers agree")

		// A comment under an article.
		lan.Open("/articles/new").Press("Done", "title", "On lines", "text", "A line has no end.").Is(200).Click("Publish").Press("Publish now", "slug", "lines").Is(200)
		minh.Open("/@lan/lines").Press("Comment", "text", "Has a ray an end?").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("Minh commented on your text", "On lines").ClickOn("Minh commented on your text").Is(200).Sees("Has a ray an end?")

		// A moderator hides a post.
		lan.Open("/feed").Press("Post", "text", "Buy my pills").Is(200)
		minh.Open("/feed/all").ClickIn("Buy my pills", "Report").Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Click("Buy my pills").Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		hears(t, site)
		lan.Open("/notifications").Sees("A moderator made a decision about you").Misses("Kim made").ClickOn("A moderator made a decision about you or a text of yours").Is(200).Sees("This is an advertisement.")
	})
}

// A person follows a tag and a concept, and hears one time in a day that there is a new text.
func TestFollowTags(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		visitor.Open("/tags/knots").Is(200).Misses("Follow")
		visitor.Open("/math/concepts/determinant").Is(200).Misses("Follow")
		kim.Open("/tags/knots").Press("Follow").Is(200).Sees("Unfollow")
		kim.Open("/math/concepts/determinant").Press("Follow").Is(200).Sees("Unfollow", "It needs")
		kim.Open("/tags").Sees("You follow", "#knots", "Determinant")

		lan.Open("/feed").Press("Post", "text", "A private #knots", "audience", "followers").Is(200)
		hears(t, site)
		kim.Open("/notifications").Sees("Nothing yet.")
		lan.Open("/feed").Press("Post", "text", "Two #knots").Is(200)
		lan.Open("/feed").Press("Post", "text", "Three #knots").Is(200)
		lan.Open("/feed").Press("Post", "text", "The [[định thức]] is a number").Is(200)
		hears(t, site)
		kim.Open("/feed").Sees("2 new things")
		kim.Open("/notifications").Sees("There are new texts about #knots", "There are new texts about Determinant").Misses("Lan ")
		kim.ClickOn("There are new texts about Determinant").Is(200).Sees("is a number").Press("Unfollow").Is(200)
		kim.Open("/tags").Sees("#knots").Misses("Determinant Unfollow")
	})
}

// The settings say which news a person gets. A site without mail does not ask about letters.
func TestNotificationSettings(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/notifications/settings").Is(200).Sees("Replies and mentions", "Decisions of moderators").Misses("Digest", "No mail")
		kim.Press("Save", "page", "followers").Is(200).Sees("Your settings are saved.")
		lan.Open("/feed").Press("Post", "text", "Hello @kim").Is(200)
		lan.Open("/@kim").Press("Follow").Is(200)
		hears(t, site)
		kim.Open("/feed").Sees("1 new thing")
		kim.Open("/notifications").Sees("Lan started to follow you").Misses("mentioned you")
		lan.Open("/notifications/stop/nothing").Is(200).Press("Stop the mail").Is(404)
	})
}

// The letter goes to the address of the account, and its link ends the letters without a sign-in.
func TestNotificationByMail(t *testing.T) {
	const address = "https://learn.example"
	box := new(mailtest.Box) // for both databases, so each one has its own mail address
	withDB(t, full.Options{NoLimits: true, URL: address, Mail: box}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		me := path.Base(t.Name()) + "@example.net"
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/notifications/settings").Sees("Your account has no mail address")
		kim.Open("/settings/security").Click("Add a mail address").Press("Send the link", "address", me, "old", secret).Is(200)
		visitor.Open(strings.TrimPrefix(box.Link(t, me), address)).Press("Confirm your mail address").Is(200)
		// With the same hour at both ends, there are no quiet hours.
		kim.Open("/notifications/settings").Misses("no mail address").Press("Save", "mail_replies", "soon", "quiet_from", "7", "quiet_to", "7").Is(200).Sees("Your settings are saved.")
		lan.Open("/feed").Press("Post", "text", "Hello @kim, this is a secret of the page").Is(200)
		hears(t, site)

		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec("INSERT INTO job (name, next, until, last, tries, error) VALUES ('notify.mail', 0, 0, 0, 0, '')")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		ended := make(chan error, 1)
		go func() { ended <- site.App.Jobs().Run(ctx) }()
		var letter mail.Message
		for letter.To == "" && ctx.Err() == nil {
			for _, m := range box.List() {
				if m.To == me {
					letter = m
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		stop()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		if letter.Subject != "@lan mentioned you" || !strings.Contains(letter.Text, address+"/notifications\n") || strings.Contains(letter.Text, "secret") {
			t.Errorf("the letter is %+v", letter)
		}
		visitor.Open(strings.TrimPrefix(letter.Stop, address)).Is(200).Press("Stop the mail").Is(200).Sees("You will get no more mail")
		if got := kim.Open("/notifications/settings").Value("letters"); got != "off" {
			t.Errorf("the letters are %q", got)
		}
	})
}

// The API has the same list for a program with a token.
func TestNotificationToken(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		status, _, body := fetch(t, url+"/api/v1/notifications")
		var problem struct{ Title string }
		if status != http.StatusUnauthorized || json.Unmarshal([]byte(body), &problem) != nil {
			t.Errorf("the answer is %d %s", status, body)
		}
	})
}

func TestPushMessages(t *testing.T) {
	var box pushtest.Box
	with(t, full.Options{NoLimits: true, Push: &box}, func(t *testing.T, site *full.Site, url string) {
		name := path.Base(t.Name()) // for both databases, so each one has its own browsers
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		messages := func() []webpush.Message { return box.TakeOf(name) }
		phone := pushtest.Browser(t, name)
		fields := []string{"endpoint", phone.Endpoint, "p256dh", phone.P256dh, "auth", phone.Auth}
		kim.Open("/notifications/settings").Is(200).Sees("Push notifications")
		if kim.Data("data-key") == "" || kim.Data("data-push") != "off" {
			t.Errorf("the page has the key %q and the state %q", kim.Data("data-key"), kim.Data("data-push"))
		}
		if got := kim.Script("/notifications/devices", "endpoint", "http://localhost/x"); got != http.StatusUnprocessableEntity {
			t.Errorf("a broken address gives %d", got)
		}
		if got := kim.Script("/notifications/devices", fields...); got != http.StatusNoContent {
			t.Fatalf("a new device gives %d", got)
		}
		if got := messages(); len(got) != 1 {
			t.Errorf("a new device gets %d messages", len(got))
		}
		kim.Open("/notifications/settings?done=device").Sees("This device gets push notifications now.", "Firefox, Linux", "This device")
		if kim.Data("data-push") != "on" {
			t.Error("the page does not say that the device is on")
		}
		// With the same hour at both ends, there are no quiet hours.
		kim.Press("Save", "quiet_from", "7", "quiet_to", "7").Is(200)

		lan.Open("/feed").Press("Post", "text", "Hello @kim, this is a secret of the page").Is(200)
		hears(t, site)
		got := messages()
		if len(got) != 1 || !strings.Contains(string(got[0].Body), "@lan mentioned you") || strings.Contains(string(got[0].Body), "secret") {
			t.Fatalf("the messages are %+v", got)
		}
		var data struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(got[0].Body, &data); err != nil {
			t.Fatal(err)
		}
		kim.Open(data.URL).Is(200).Sees("a secret of the page")

		// After a new sign-in in the same browser, the messages come again when the script says that the subscription is there.
		again := enterAgain(t, url, "kim")
		again.Open("/notifications/settings").Sees("Firefox, Linux").Misses("This device")
		if got := again.Script("/notifications/devices/keep", "endpoint", phone.Endpoint); got != http.StatusNoContent {
			t.Errorf("the old device gives %d", got)
		}
		if got := again.Script("/notifications/devices/keep", "endpoint", phone.Endpoint+"x"); got != http.StatusNotFound {
			t.Errorf("an unknown device gives %d", got)
		}
		if got := lan.Script("/notifications/devices/keep", "endpoint", phone.Endpoint); got != http.StatusNotFound {
			t.Errorf("the device of another person gives %d", got)
		}
		again.Open("/notifications/settings").Sees("This device").Press("Turn off").Is(200).Sees("The device gets no more push notifications.").Misses("Firefox, Linux")
		lan.Open("/feed").Press("Post", "text", "Hello again @kim").Is(200)
		hears(t, site)
		if got := messages(); len(got) != 0 {
			t.Errorf("a removed device gets %+v", got)
		}

		status, _, script := fetch(t, url+"/notifications/worker.js")
		if status != http.StatusOK || !strings.Contains(script, "/assets/") || strings.Contains(script, `"ICON"`) {
			t.Errorf("the worker has the status %d: %s", status, script)
		}
	})
}

// An open page hears that something is new, until the person signs out.
func TestLiveBell(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- site.App.Live().Run(ctx) }()
		for !site.App.Live().Running() {
			time.Sleep(time.Millisecond)
		}
		kim.Open("/threads/new").Press("Ask", "title", "Is zero even?").Is(200)
		question := kim.URL
		if at := kim.Data("data-live"); at != "/api/v1/stream" {
			t.Errorf("the page has the stream %q", at)
		}
		for range 2 {
			next := kim.Listen("/api/v1/stream")
			if got := next(); got != `{"kind":"ready"}` {
				t.Fatalf("the first signal is %s", got)
			}
			lan.Open(question).Press("Answer", "text", "Yes.").Is(200)
			hears(t, site)
			if got := next(); got != `{"kind":"notify"}` {
				t.Fatalf("the signal is %s", got)
			}
			kim.Open("/feed").Press("Sign out").Is(200)
			if got := next(); got != "" {
				t.Errorf("after the sign-out there is the signal %s", got)
			}
			kim = enterAgain(t, url, "kim")
		}
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
}

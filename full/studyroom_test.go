package full_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ui/uitest"
)

// Two members learn at the same time. The clock goes with them to the pages where they read, and in the break they talk.
func TestStudyRoom(t *testing.T) {
	withDB(t, full.Options{NoLimits: true}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan bool)
		go func() {
			defer close(done)
			_ = site.App.Live().Run(ctx)
		}()
		defer func() {
			stop()
			<-done
		}()
		for !site.App.Live().Running() {
			time.Sleep(time.Millisecond)
		}
		// On Postgres the server hears a moment later who came or left.
		sees := func(b *uitest.Browser, page, want string) {
			t.Helper()
			for range 100 {
				if strings.Contains(b.Open(page).Text, want) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			b.Sees(want)
		}
		install(t, site)
		kim, lan, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), uitest.NewBrowser(t, url)
		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group, _, _ := strings.Cut(kim.URL, "?")
		visitor.Open(group).Is(200).Misses("Learn at the same time")
		visitor.Open(group + "/study").Sees("Sign in").Misses("minutes of work")
		lan.Open(group).Misses("Learn at the same time")
		lan.Open(group + "/study").Is(403)
		lan.Open(group).Press("Join").Is(200)
		kim.Open(group+"/goal?book=volume:math/L1").Press("Save", "thing", "section:math/L1/01-lines", "until", "").Is(200)

		// The form says what is wrong, and keeps what Kim wrote.
		kim.Open(group).Sees("Learn at the same time").Click("Open a study room").Is(200).Misses("Last rooms")
		kim.Press("Start", "clock", "own", "work", "2", "rest", "10").Is(422).Sees("The work has 5 to 120 minutes.")
		if got := kim.Value("rest"); got != "10" {
			t.Errorf("the break is now %q", got)
		}
		kim.Press("Start", "clock", "own", "work", "", "rest", "10").Is(422).Sees("The work has 5 to 120 minutes.")
		kim.Press("Start", "clock", "50-10", "address", "http://call.example.org").Is(422).Sees("The address of a call begins with https://")
		kim.Press("Start", "clock", "50-10", "address", "https://call.example.org/room").Is(200).Sees("50 minutes", "Work until", "Kim @kim reads", "The talk opens in the break.", "Open the call")
		if got := kim.Link("Open the call"); got != "https://call.example.org/room" {
			t.Errorf("the link of the call is %s", got)
		}

		// Lan finds the room on the page of the group, and comes in.
		sees(lan, group, "1 person learns now.")
		lan.Sees("Kim", "Work until")
		lan.Open("/groups").Sees("1 person learns now.")
		lan.Open("/today").Sees("Your groups", "1 person learns now.").Press("Join").Is(200).Sees("Kim @kim reads", "Lan @lan reads")
		lan.Open("/today").Sees("Kim, Lan 2 people learn now.").Click("To the room").Is(200)
		lan.Press("Notes").Is(200).Sees("Study room")
		if !strings.HasSuffix(lan.URL, "/notes") {
			t.Errorf("the notes are at %s", lan.URL)
		}
		sees(kim, group+"/study", "Lan @lan writes notes")

		// To read leads to the next section of the goal, with the clock at the top.
		kim.Press("Read").Is(200).Sees("The equation", "Study room").Press("Mark as read").Is(200)
		kim.Open(group+"/study").Press("Read").Is(200).Sees("Two lines", "Study room")
		kim.Press("Mark as read").Open(group + "/study").Press("Read").Is(200)
		if !strings.HasSuffix(kim.URL, "/math") {
			t.Errorf("after the last section, the button leads to %s", kim.URL)
		}
		kim.Open(group + "/study").Press("Cards").Is(200).Sees("Study room")
		sees(kim, group, "Kim, Lan")
		kim.Sees("To the room", "2 people learn now.").Misses("Open a study room")

		// In the break the chat of the group is on the page. The start goes back, as if the time passed.
		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec("UPDATE room_room SET began = ?", time.Now().Add(-52*time.Minute))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		kim.Open(group+"/study").Sees("Break until", "8 minutes").Misses("The talk opens in the break.")
		kim.Press("Send", "text", "How far are you?").Is(200).Sees("Break until", "How far are you?")
		lan.Open(group+"/study").Sees("How far are you?").Press("Send", "text", "Almost done.").Is(200).Sees("How far are you?", "Almost done.")

		// The one who leaves sees how many people there were, and can tell them one sentence.
		kim.Press("Leave").Is(200).Sees("You learned together", "2 people, 52 minutes", "Lan @lan writes notes", "You can tell the others one sentence.").Misses("Kim @kim goes through cards")
		kim.Press("Send", "text", "See you tomorrow.").Is(200).Misses("You learned together")
		kim.Open("/notes").Misses("Study room")
		for len(site.App.Live().Visits(number(t, d))) != 1 {
			time.Sleep(time.Millisecond)
		}
		lan.Open(group+"/study").Sees("See you tomorrow.").Press("Leave").Is(200).Sees("2 people, 52 minutes", "Last rooms", "Start")
		sees(lan, group, "Open a study room")
		kim.Open(group+"/study").Sees("Last rooms", "It does not keep who was there.").Misses("Join")
	})
}

// number returns the id of the only study room.
func number(t *testing.T, d *db.DB) (out id.ID) {
	t.Helper()
	if err := d.Read(t.Context(), func(tx *db.Tx) (err error) {
		out, err = tx.One[id.ID]("SELECT id FROM room_room")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

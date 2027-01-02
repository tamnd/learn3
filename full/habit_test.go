package full_test

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/mail"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/notify"
	"github.com/tamnd/learn3/ui/uitest"
)

// The reminder and the letter of the week say the same as the page Today and the page of the group.
func TestHabits(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		says := func(who string) (notify.Lesson, notify.Work) {
			t.Helper()
			person, err := site.Accounts.Find(t.Context(), who)
			if err != nil {
				t.Fatal(err)
			}
			v, err := site.Accounts.ViewerOf(t.Context(), person)
			if err != nil {
				t.Fatal(err)
			}
			next, work, err := site.Habits(t.Context(), v)
			if err != nil {
				t.Fatal(err)
			}
			return next, work
		}
		kim.Script("/look", "zone", "UTC")
		lan.Script("/look", "zone", "UTC")
		if next, work := says("kim"); next.Did || next.Seen.IsZero() || work.Days != 0 {
			t.Errorf("Kim did nothing, and the letters say %+v and %+v", next, work)
		}

		kim.Open("/groups/new").Press("Make the group", "name", "Topology", "template", "community").Is(200)
		group := strings.TrimPrefix(kim.URL, url)
		kim.Open(group+"/goal?book=volume:math/L1").Press("Save", "thing", "section:math/L1/01-lines", "until", "").Is(200)
		lan.Open(group).Press("Join").Is(200)
		kim.Open(equations).Press("Mark as read").Is(200)
		kim.Open(equations).Press("Save", "text", "Each line has an equation.").Is(200)
		hears(t, site)
		next, work := says("kim")
		if !next.Did || next.Title != "Two lines" || next.Number != "1.2" || next.URL != "/math/L1/01-lines/02-two-lines" {
			t.Errorf("the next step is %+v", next)
		}
		// Nobody shows their place in the group, so the letter says nothing about it.
		if work.Days != 1 || work.Sections != 1 || work.Sentences != 1 || work.Exercises != 0 || work.Next != next || len(work.Goals) != 0 {
			t.Errorf("the week is %+v", work)
		}
		kim.Open(group).Press("Show my place").Is(200)
		if _, work := says("kim"); len(work.Goals) != 1 || work.Goals[0] != (notify.Goal{Group: "Topology", Title: "Lines", People: 1, Read: 1, All: 2}) {
			t.Errorf("the groups are %+v", work.Goals)
		}
		lan.Open(group).Press("Show my place").Is(200)
		if _, work := says("kim"); len(work.Goals) != 1 || work.Goals[0].People != 2 || work.Goals[0].Read != 1 || work.Goals[0].All != 4 {
			t.Errorf("the groups are %+v", work.Goals)
		}
	})
}

// A person chooses a time, the reminder comes by mail, and its link stops it and nothing else.
func TestReminderByMail(t *testing.T) {
	const address = "https://learn.example"
	box := new(mailtest.Box)
	withDB(t, full.Options{NoLimits: true, URL: address, Mail: box}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		install(t, site)
		me := path.Base(t.Name()) + "@example.net"
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		kim.Open("/settings/security").Click("Add a mail address").Press("Send the link", "address", me, "old", secret).Is(200)
		visitor.Open(strings.TrimPrefix(box.Link(t, me), address)).Press("Confirm your mail address").Is(200)
		kim.Open("/math/L1").Is(200).Press("To learn").Is(200)
		kim.Open("/notifications/settings").Sees("A reminder to learn", "The letter of your week").Press("Save", "reminder", "00:00", "week", "on").Is(200).Sees("Your settings are saved.")
		if at := kim.Value("reminder"); at != "00:00" {
			t.Fatalf("the reminder is at %q", at)
		}

		// The clock of the site is the real one, so the time of the reminder moves to now.
		person, err := site.Accounts.Find(t.Context(), "kim")
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			if _, err := tx.Exec("UPDATE notify_person SET zone = 'UTC', remind = ?, reminded = 0 WHERE person = ?", now.Hour()*60+now.Minute(), person); err != nil {
				return err
			}
			_, err := tx.Exec("INSERT INTO job (name, next, until, last, tries, error) VALUES ('notify.habits', 0, 0, 0, 0, '')")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		letter := arrives(t, site, box, me)
		if !strings.Contains(letter.Text, address+"/math/") || !strings.HasSuffix(letter.Stop, "?of=reminder") {
			t.Errorf("the letter is %+v", letter)
		}
		visitor.Open(strings.TrimPrefix(letter.Stop, address)).Is(200).Press("Stop the reminders").Is(200).Sees("You will get no more reminders")
		kim.Open("/notifications/settings")
		if at, letters := kim.Value("reminder"), kim.Value("letters"); at != "" || letters != "day" {
			t.Errorf("the reminder is at %q, and the letters are %q", at, letters)
		}
	})
}

// arrives runs the jobs until a person gets a letter.
func arrives(t *testing.T, site *full.Site, box *mailtest.Box, to string) (letter mail.Message) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- site.App.Jobs().Run(ctx) }()
	for letter.To == "" && ctx.Err() == nil {
		for _, m := range box.List() {
			if m.To == to {
				letter = m
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	return letter
}

package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The page with the progress shows the days with work, the goal of the week, and what a person did on each day.
func TestDaysOfWork(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)

		// The browser gives the time zone once. After that only the person changes it.
		for _, zone := range []string{"Asia/Ho_Chi_Minh", "Europe/Paris"} {
			if got := kim.Script("/look", "zone", zone); got != 200 {
				t.Errorf("the answer to the zone %s is %d", zone, got)
			}
			if got := kim.Open("/settings").Value("zone"); got != "Asia/Ho_Chi_Minh" {
				t.Errorf("the zone is %q", got)
			}
		}
		kim.Press("Save", "zone", "Nowhere/City").Is(422).Sees("here is no time zone with this name")
		kim.Open("/settings").Press("Save", "zone", "Europe/Paris").Is(200)
		if got := visitor.Script("/look", "zone", "Europe/Paris"); got != 200 {
			t.Errorf("a visitor gets %d", got)
		}
		visitor.Open("/progress").Sees("Sign in")

		// A person who did nothing sees where to start.
		kim.Open("/progress").Is(200).Sees("What you read and what you know stands here.", "Choose a book", "Days of work", "This week: 0 of 3 days", "Only you can see this page.").Misses("Learned")

		// The first section makes the day green.
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		heard()
		kim.Open("/progress").Is(200).Sees("This week: 1 of 3 days", "1 section", "1 new this week", "New: determinant", "Lines in the plane")

		// More work on the same day changes only the list.
		kim.Open("/notes").Click("New note").Press("Done", "title", "Rank", "text", "Two pivots.").Is(200)
		kim.Open("/math/item/exr:meet").Press("I did it on paper").Press("Right").Is(200)
		heard()
		kim.Open("/progress").Sees("This week: 1 of 3 days", "1 exercise. 1 right.", "Two pivots.").Click("Rank").Is(200)

		// The goal and the pauses.
		kim.Open("/progress").Press("Save", "days", "5").Is(200).Sees("This week: 1 of 5 days")
		kim.Press("Make a pause", "weeks", "2").Is(200).Sees("You have a pause this week.", "Pause from").Press("Remove").Is(200).Sees("This week: 1 of 5 days").Misses("Pause from ")
		kim.Press("Make a pause", "weeks", "100").Is(422)

		// An older week. A wrong address shows this week.
		kim.Open("/progress?week=2020-01-08").Is(200).Sees("Nothing in this week.", "Next week")
		kim.Open("/progress?week=soon").Is(200).Sees("This week")

		// Each person has their own days, and the page of another person does not have them.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/progress").Sees("This week: 0 of 3 days")
		lan.Open("/@kim").Is(200).Misses("Days of work", "days")
		lan.Press("Use", "lang", "vi").Open("/progress").Sees("Những gì bạn biết")
	})
}

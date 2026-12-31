package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// twoChapters are the changes for install that put the second section of the small pack into a chapter of its own.
var twoChapters = []string{
	`"state": {"vi": "draft"}},
      {"path": "L1/01-lines/02-two-lines"`, `"state": {"vi": "draft"}}]},
    {"number": "2", "title": {"en": "Points"}, "sections": [
      {"path": "L1/01-lines/02-two-lines"`,
}

// A new person chooses a book and says what they know of it. Then the page of the day has their first step.
func TestStart(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site, twoChapters...)
		uitest.NewBrowser(t, url).Open("/start").Sees("Password")
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/today").Is(200).Sees("What do you want to learn?", "Books to start with", "Lines in the plane")
		kim.Click("Look at all books").Is(200)
		kim.Open("/start").Is(200).Sees("What do you want to learn?", "Lines in the plane").ClickOn("Lines in the plane").Is(200)
		kim.Sees("Where do you begin?", "1 Lines", "line", "2 Points", "determinant", "On how many days in a week").Misses("This book builds on")
		if status := kim.Script("/start/math/L1", "days", "9"); status != 422 {
			t.Errorf("9 days in a week give the status %d", status)
		}
		kim.Open("/start/math/L1").Press("Start", "can", "1", "days", "4").Is(200)
		if !strings.HasSuffix(kim.URL, "/today") {
			t.Errorf("the start leads to %s", kim.URL)
		}
		kim.Sees("Two lines", "Lines in the plane, chapter 2", "On your list, and you are ready for it").Misses("What do you want to learn?", "New in your head")
		kim.Click("Continue").Is(200).Press("Mark as read").Is(200)
		kim.Open("/today").Sees("1 of 4 days", "New in your head", "Determinant").Misses("Line ")
		kim.Open("/progress").Is(200).Sees("4")

		// What a person said already stays, and a book that they read is not a problem.
		kim.Open("/start/math/L1").Is(200).Press("Start").Is(200)
		kim.Open("/start/math/L9").Is(404)
		kim.Open("/start/physics/L1").Is(404)

		// A person who knows all begins at the front.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/start/math/L1").Press("Start", "can", "1", "can", "2").Is(200).Sees("chapter 1")
		lan.Press("Use", "lang", "vi").Open("/start/math/L1").Is(200).Sees("Bạn bắt đầu từ đâu?")
	})
}

// A person can begin a book before the one that it builds on, and the page of the day does what they chose.
func TestStartLater(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site, twoBooks...)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/start/math/L2").Is(200).Sees("This book builds on Lines in the plane.").Press("Start").Is(200).Sees("Where lines meet", "Two lines", "You put it on your list")
		kim.Open("/start/math/L2").Click("Lines in the plane").Is(200).Sees("1 Lines").Misses("This book builds on")

		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/math/L2/01-lines/02-two-lines").Press("Mark as read").Is(200)
		lan.Open("/start/math/L1").Press("Start").Is(200).Sees("Lines in the plane, chapter 1", "On your list, and you are ready for it")
	})
}

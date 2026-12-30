package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The first page of a member says what to do now, and it comes to an end.
func TestToday(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		uitest.NewBrowser(t, url).Open("/today").Sees("Password")
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/").Is(200).Sees("What do you want to learn?").Misses("This week", "Your plan for today", "New in your head")
		kim.Click("Go to the library").Is(200)

		// The next section of the last book is the step, and it is in the plan until the person read a section.
		kim.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		kim.Open("/today").Is(200).Sees("Lines in the plane, chapter 1", "1.2 Two lines", "1 of 2", "Continue", "Your plan for today", "1 of 2 done", "Read 1.1", "Solve", "1 of 3 days.", "New in your head", "line").Misses("What do you want to learn?", "Choose another")
		kim.Click("Continue").Is(200).Sees("Two lines").Press("Mark as read").Is(200).Press("Make these cards").Is(200)
		kim.Open("/today").Is(200).Sees("What comes next?", "Review 2 cards", "2 sections today")
		kim.Click("Review").Is(200).Press("Good").Is(200).Press("Good").Is(200)
		kim.Open("/today").Sees("2 cards reviewed", "2 of 2 remembered at once").Misses("Review 2 cards")

		// A step of a path in the words of the person is done here. A step in the books is the next step.
		kim.Open("/paths/new").Press("Make the path", "title", "The exam").Is(200).Press("Add", "note", "Ask Lan").Is(200)
		kim.Open("/today").Sees("Ask Lan", "The exam")
		kim.PressIn("Ask Lan", "Mark as done").Is(200).Sees("Today").Misses("Ask Lan")
		kim.Open("/paths/new?goal=concept:math/plane").Press("Make the path").Is(200)
		kim.Open("/today").Sees("Plane", "Mark as done")
		minh := enter(t, site, url, "minh", "Minh")
		minh.Open("/paths/new?goal=concept:math/determinant").Press("Make the path").Is(200)
		minh.Open("/today").Sees("Next in your path Determinant", "0 of 2", "Your plan for today").Misses("What do you want to learn?")

		// Two exercises are enough for a day.
		kim.Open("/math/item/exr:meet").Press("Save for later", "text", "Put one line into the other").Is(200)
		kim.Open("/today").Sees("Solve", "Find the point")

		// The plan is at its end when all is done.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/math/item/exr:meet").Press("I did it on paper").Is(200).Press("Right").Is(200)
		lan.Open("/today").Sees("Done for today", "1 exercise tried", "1 of 1 right")
		lan.Press("Use", "lang", "vi")
		lan.Open("/today").Sees("Hôm nay", "Hôm nay đã xong", "Đã làm 1 bài tập", "Xin chào, Lan")
	})
}

// A note about a section says that the person is in it, so it comes before the other books.
func TestTodayBegun(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Ask("/notes/margin", "page", "section:math/L1/01-lines/02-two-lines", "quote", "Two lines", "lang", "en")
		kim.Open("/today").Is(200).Sees("1.2 Two lines", "You wrote about it today", "0 of 2").Misses("What do you want to learn?")
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		kim.Open("/today").Misses("You wrote about it today").Sees("1.1 The equation")
	})
}

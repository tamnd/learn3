package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person chooses a goal, makes a path to it, and the steps are done as soon as they read.
func TestPathToGoal(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/paths").Is(200).Sees("Nobody shared a path yet.").Misses("New path")
		visitor.Open("/paths/new").Sees("Sign in")
		visitor.Open("/math/concepts/determinant").Is(200).Misses("Make a path to it")

		kim.Open("/paths").Is(200).Sees("A path leads you to a goal in steps.").Click("New path").Is(200)
		kim.Open("/paths/new?q=nonsense").Is(200).Sees("Nothing has this name.")
		kim.Open("/paths/new?q=determ").Is(200).Click("Determinant").Is(200).Sees("Concepts on the way", "Two lines", "Short check")
		kim.Press("Make the path").Is(200).Sees("0 of 2", "Next step", "Two lines")
		page := kim.URL
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		kim.Open(page).Is(200).Sees("1 of 2")
		kim.Open("/paths").Sees("Determinant")

		kim.Open("/math/L1").Click("Make a path to it").Is(200).Sees("Also what I need before the book")
		kim.Open("/math/concepts/determinant").Click("Make a path to it").Is(200)
		kim.Open("/paths/new?goal=nothing").Is(404)
		kim.Open("/paths/new?goal=concept:math/nothing").Is(422).Sees("There is nothing with the name")

		lan := enter(t, site, url, "lan", "Lan")
		lan.Open(page).Is(404)
		lan.Press("Use", "lang", "vi")
		lan.Open("/paths").Is(200).Sees("Lộ trình đưa bạn đến một mục tiêu")
	})
}

// A few questions make the path shorter.
func TestPathCheck(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/paths/new?goal=concept:math/determinant").Click("Short check").Is(200).Sees("Question 1 of at most 20", "Can you work with this?")
		for range 5 {
			if !strings.Contains(kim.URL, "/paths/check") {
				break
			}
			kim.Press("Yes, I can").Is(200)
		}
		kim.Sees("You know everything on the way to this goal.")

		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/paths/check?goal=concept:math/determinant").Is(200)
		for range 5 {
			if !strings.Contains(lan.URL, "/paths/check") {
				break
			}
			lan.Press("It is new to me").Is(200)
		}
		lan.Sees("Make the path")
	})
}

// A path by hand: words, things from a search, another order, a public page and a copy.
func TestPathByHand(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/paths/new").Press("Make the path", "title", " ").Is(422).Sees("Give the path a title")
		kim.Open("/paths/new").Press("Make the path", "title", "The exam", "why", "It is in June").Is(200).Sees("Add steps", "0 steps")
		page := strings.TrimSuffix(kim.URL, "/add")
		kim.Press("Add", "note", "Ask Lan").Is(200).Sees("1 step")
		kim.Open(page+"/add?q=two").PressIn("Two lines", "Add").Is(200).Sees("2 steps", "In the path")
		kim.Open(page+"/add?q=exr:meet").PressIn("Find the point", "Add").Is(200).Sees("3 steps")
		kim.Open(page+"/add").Press("Add", "note", " ").Is(422).Sees("A step has a thing to learn, or some words")

		kim.Open(page).Is(200).Sees("Ask Lan", "It is in June", "0 of 3")
		if ask, two := strings.Index(kim.Text, "Ask Lan"), strings.LastIndex(kim.Text, "Two lines"); ask > two {
			t.Error("the steps are not in their order")
		}
		kim.PressIn("Ask Lan", "Mark as done").Is(200).Sees("1 of 3").PressIn("Ask Lan", "Mark as not done").Is(200).Sees("0 of 3")

		kim.Open(page+"/edit").PressIn("Two lines", "Move up").Is(200)
		if ask, two := strings.Index(kim.Text, "Ask Lan"), strings.Index(kim.Text, "Two lines"); ask < two {
			t.Error("the step did not move")
		}
		kim.Click("1.2 Two lines").Is(200).Press("Save", "note", "Only the first half", "due", "2027-03-01", "rule", "hand", "place", "3").Is(200)
		kim.Open(page).Sees("Only the first half", "Until 1 March 2027")

		lan := enter(t, site, url, "lan", "Lan")
		lan.Open(page).Is(404)
		kim.Open(page+"/edit").Press("Save", "title", "The exam in June", "public", "true").Is(200).Sees("public")
		lan.Open("/paths").Is(200).Click("The exam in June").Is(200).Sees("Only the first half").Misses("Mark as done", "Next step")
		lan.Open(page + "/edit").Is(404)
		uitest.NewBrowser(t, url).Open(page).Is(200).Sees("The exam in June").Misses("Make my own copy")
		lan.Open(page).Press("Make my own copy").Is(200).Sees("This is a copy of", "0 of 3")
		if lan.URL == page {
			t.Error("the copy has the address of the first one")
		}

		kim.Open(page+"/edit").PressIn("Ask Lan", "Take out").Is(200).Misses("Ask Lan")
		kim.Open(page).Press("Put away").Is(200).Sees("1 path that you put away").Click("The exam in June").Is(200).Press("Take back").Is(200).Misses("put away")
		kim.Click("Delete").Is(200).Press("Delete").Is(200)
		lan.Open(page).Is(404)
		lan.Open("/paths").Sees("The exam in June")
	})
}

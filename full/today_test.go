package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The first page of a member has what waits for them, and it says when nothing waits.
func TestToday(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		uitest.NewBrowser(t, url).Open("/today").Sees("Password")
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/").Is(200).Sees("What do you want to learn?").Misses("That is all for today.")
		kim.Click("Go to the library").Is(200)

		// Without a path, the next section of the last book is there.
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200).Press("Make these cards").Is(200)
		kim.Open("/today").Is(200).Sees("Read on", "Lines in the plane", "Sections: 1 of 2", "2 cards, about 1 minute", "That is all for today.").Misses("What do you want to learn?")
		kim.Click("Look at the cards").Is(200).Press("Yes").Is(200).Press("Yes").Is(200)
		kim.Open("/today").Misses("Look at the cards")

		// A path has the next step, and a step in the words of the person is done here.
		kim.Open("/paths/new").Press("Make the path", "title", "The exam").Is(200).Press("Add", "note", "Ask Lan").Is(200)
		kim.Open("/today").Sees("Next in your paths", "Ask Lan", "The exam", "0 of 1").Misses("Read on")
		kim.PressIn("Ask Lan", "Mark as done").Is(200).Sees("Today", "Read on").Misses("Ask Lan")
		kim.Open("/paths/new?goal=concept:math/plane").Press("Make the path").Is(200)
		kim.Open("/today").Sees("Next in your paths", "0 of")

		// An exercise that the person began.
		kim.Open("/math/item/exr:meet").Press("Save for later", "text", "Put one line into the other").Is(200)
		kim.Open("/today").Sees("Exercises that you did not finish").Click("Find the point Exercise 1.1 · Lines in the plane · Not finished · now").Is(200)

		// Somebody who only did an exercise is done.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/math/item/exr:meet").Press("I did it on paper").Is(200).Press("Right").Is(200)
		lan.Open("/today").Sees("Nothing waits for you.")
		lan.Press("Use", "lang", "vi")
		lan.Open("/today").Sees("Hôm nay", "Không còn gì đợi bạn.")
	})
}

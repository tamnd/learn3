package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person makes cards from a section and from a note, answers them, and sees what that says about a concept.
func TestReview(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() {
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/review").Sees("Sign in")
		visitor.Open("/math/concepts/line").Is(200).Misses("Make a card")
		kim.Open("/review").Is(200).Sees("You have no cards yet", "Choose a book").Misses("Undo the last answer")

		// The end of a section offers cards after the person read it.
		const section = "/math/L1/01-lines/02-two-lines"
		kim.Open(section).Misses("Make these cards").Press("Mark as read").Is(200).Sees("Keep it with 2 cards", "have a common point?")
		kim.Press("Make these cards").Is(200).Sees("You have 2 cards from this section").Misses("Make these cards")
		if !strings.HasSuffix(kim.URL, section+"#cards") {
			t.Errorf("after the cards the page is %s", kim.URL)
		}
		kim.Open("/math/item/thm:one-point").Is(200).Sees("You have a card of this")
		kim.Open("/math/item/exr:meet").Is(200).Misses("Make a card")
		kim.Open("/math/concepts/determinant").Is(200).Misses("Make a card") // its section has no definition of it
		kim.Open("/math/concepts/line").Is(200).Press("Make a card").Is(200).Sees("You have a card of this").Press("Remove").Is(200).Sees("Make a card").Press("Make a card").Is(200)

		// The first card is the check, then come the theorem and the concept.
		kim.Open("/review").Is(200).Sees("1 of 3", "have a common point?", "No. Two times", "In the book", "5 min").Misses("Undo the last answer")
		kim.Press("Good").Is(200).Sees("2 of 3", "What does it say?", "Undo the last answer").Misses("have a common point?")
		kim.Press("Undo the last answer").Is(200).Sees("1 of 3", "have a common point?").Press("Good").Is(200)
		kim.Press("Good").Is(200).Sees("3 of 3", "What is this?")
		kim.Press("Good").Is(200).Sees("3 cards done today", "You remembered 3 of 3").Misses("wait")
		heard()
		kim.Open("/review").Sees("New in your head").Link("Line")
		kim.Open("/math/concepts/line").Sees("You have met this", "(card)")
		kim.Open("/review").Press("Undo the last answer").Is(200).Sees("What is this?")

		// A card in a note.
		kim.Open("/notes/new").Press("Done", "title", "My lines", "text", "::: card\nHow many points do two lines share?\n---\nOne, or none, or all.\n:::").Is(200)
		heard()
		kim.Open("/review").Is(200).Sees("3 of 4").Press("Good").Is(200).Sees("How many points do two lines share?", "In your note My lines")
		kim.Open("/review/cards").Is(200).Sees("1 card for today", "My lines", "Remove", "Minutes for a day").Press("Save", "minutes", "20").Is(200)
		if got := kim.Value("minutes"); got != "20" {
			t.Errorf("the minutes are %s", got)
		}
		kim.Press("Save", "minutes", "0").Is(422).Sees("Choose from 1 to 240 minutes")

		lan := enter(t, site, url, "lan", "Lan")
		lan.Press("Use", "lang", "vi").Open("/math/concepts/line").Press("Tạo thẻ nhớ").Is(200)
		lan.Open("/review").Is(200).Sees("Thẻ nhớ", "đường thẳng", "Đây là gì?", "1 trên 1", "Được").Misses("My lines")
	})
}

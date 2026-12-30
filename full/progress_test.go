package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person reads a section, solves an exercise, and sees what that says about a concept.
func TestProgress(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() { // the result of an exercise comes to the progress through the events
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/progress").Sees("Sign in")
		visitor.Open("/math/L1/01-lines/02-two-lines").Is(200).Misses("Mark as read")
		visitor.Open("/math/concepts/determinant").Is(200).Misses("This is new to you")

		kim.Open("/progress").Is(200).Sees("What you read and what you know stands here.")
		kim.Open("/math/concepts/determinant").Is(200).Sees("This is new to you", "I have seen it", "I can do this").Misses("Why?")

		// Read a section.
		kim.Open("/math/L1/01-lines/02-two-lines").Is(200).Misses("is read", "What did you understand?").Press("Mark as read").Is(200).Sees("Section 1.2 is read", "1 of 2 in this chapter", "Undo", "What did you understand?").Misses("Mark as read")
		if !strings.HasSuffix(kim.URL, "/math/L1/01-lines/02-two-lines#read") {
			t.Errorf("after the reading the page is %s", kim.URL)
		}
		kim.Open("/math/L1").Is(200).Sees("Sections that you read: 1 of 2", "Continue 1.1", "1 min read")
		kim.Open("/math/concepts/determinant").Sees("You have met this", "Two lines", "you read it", "I can do this").Misses("I have seen it")
		kim.Open("/progress").Sees("What you know", "1 of 2 sections", "1 section", "1 new this week").Click("Continue 1.1").Is(200).Sees("The equation")
		kim.Open("/progress/concepts").Is(200).Sees("Your concepts", "You have met these").Click("determinant").Is(200)

		// Solve an exercise about the concept.
		kim.Open("/math/item/exr:meet").Press("I did it on paper").Press("Right in part").Is(200)
		heard()
		kim.Open("/math/concepts/determinant").Sees("You have worked with this", "Find the point", "right in part").Misses("I can do this")
		kim.Open("/math/item/exr:meet").Press("Right").Is(200)
		heard()
		kim.Open("/math/concepts/determinant").Sees("You have worked with this").Misses("right in part").PressIn("Find the point", "Remove").Is(200).Sees("You have met this")

		// Say it.
		kim.Press("I can do this").Is(200).Sees("You have worked with this", "You said that you can do this.").PressIn("You said that", "Remove").Is(200).Sees("You have met this")

		// Take the reading back.
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Undo").Is(200).Sees("Mark as read")
		kim.Open("/math/L1").Misses("Sections that you read")
		kim.Open("/math/concepts/determinant").Sees("This is new to you")

		// The tabs lead from one page to the other.
		kim.Open("/practice").Click("Progress").Is(200)
		if !strings.HasSuffix(kim.URL, "/progress") {
			t.Errorf("the tab leads to %s", kim.URL)
		}

		lan := enter(t, site, url, "lan", "Lan")
		lan.Press("Use", "lang", "vi").Open("/math/concepts/determinant").Sees("Khái niệm này mới với bạn", "Tôi làm được")
		lan.Open("/progress").Is(200).Sees("Những gì bạn biết")
		visitor.Open("/progress/concepts").Sees("Sign in")
	})
}

// A new edition with other names keeps what a person did.
func TestProgressAfterNewNames(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/math/L1/01-lines/02-two-lines").Press("Mark as read").Is(200)
		kim.Open("/math/concepts/line").Press("I can do this").Is(200)
		install(t, site, "2026.12.27", "2027.01.02", "L1/01-lines/02-two-lines", "L1/01-lines/02-pairs",
			`"sections": {`, `"sections": {"L1/01-lines/02-two-lines": "L1/01-lines/02-pairs", `)
		kim.Open("/math/L1/01-lines/02-pairs").Is(200).Sees("Section 1.2 is read")
		kim.Open("/math/L1").Sees("Sections that you read: 1 of 2")
		kim.Open("/progress").Is(200).Sees("1 of 2 sections")
		kim.Open("/progress/concepts").Is(200).Sees("You have worked with these")
		kim.Open("/math/L1/01-lines/02-pairs").Press("Undo").Is(200).Sees("Mark as read")
	})
}

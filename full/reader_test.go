package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person reads a chapter to its end, writes what they understood, and says which concepts they can explain.
func TestSectionEnd(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		const first, second = "/math/L1/01-lines/01-equations", "/math/L1/01-lines/02-two-lines"
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open(first).Is(200).Sees("Lines in the plane", "Chapter 1", "1 minute left", "Next: 1.2 Two lines").Misses("Mark as read", "What did you understand?", "Try an exercise")

		// Before the end there is only the button.
		kim.Open(second).Is(200).Sees("Mark as read", "Try an exercise").Misses("What did you understand?", "Can you explain these?")
		kim.Click("Try an exercise").Is(200).Sees("Find the point")

		// One sentence for a section. A second one takes its place.
		kim.Open(second).Press("Mark as read").Is(200).Sees("Section 1.2 is read", "1 of 2 in this chapter", "Only you can see this.")
		kim.Press("Save", "text", "Two lines meet when the *determinant* is not zero.").Is(200).Sees("What did you understand?", "Two lines meet when the determinant is not zero.", "Share")
		if !strings.HasSuffix(kim.URL, second+"#read") {
			t.Errorf("after the sentence the page is %s", kim.URL)
		}
		kim.Press("Save", "text", "The determinant says it.").Is(200).Sees("The determinant says it.", "you wrote:").Misses("Two lines meet when the determinant")
		kim.Press("Save", "text", strings.Repeat("a", 501)).Is(422).Sees("Write at most 500 characters about what you understood, and this has 501")
		kim.Open(second).Click("Share").Is(200)
		if got := kim.Value("text"); got != "The determinant says it." {
			t.Errorf("the post begins with %q", got)
		}

		// The concepts of the section.
		kim.Open(second).PressIn("determinant", "Not yet").Is(200).Sees("Can you explain these?", "Not yet")
		if !strings.HasSuffix(kim.URL, second+"#read") {
			t.Errorf("after the answer the page is %s", kim.URL)
		}
		kim.Open("/math/concepts/determinant").Sees("You said that you have seen it.")

		// The end of the chapter shows all sentences.
		kim.Open(first).Press("Mark as read").Is(200).Sees("Chapter 1 is finished", "Sections: 2. New concepts: 2.", "What you wrote in this chapter", "The determinant says it.")

		// Undo keeps the sentence.
		kim.Open(second).Press("Undo").Is(200).Sees("Mark as read", "The determinant says it.").Misses("is read")

		// The last exercise is solved, so the page offers none.
		kim.Open("/math/item/exr:meet").Press("I did it on paper").Press("Right").Is(200)
		kim.Open(second).Misses("Try an exercise")

		// Selected words can begin a question.
		kim.Open("/threads/new?about=section:math/L1/01-lines/02-two-lines&block=thm:one-point&quote=two+lines").Is(200).Sees("Two lines meet in one point", "Theorem 1.2")
		if got := kim.Value("text"); got != "> two lines\n\n" {
			t.Errorf("the question begins with %q", got)
		}
		if _, body := visitor.Ask("/notes/understood", "section", "section:math/L1/01-lines/02-two-lines", "text", "no"); !strings.Contains(body, "Sign in") {
			t.Error("a visitor does not get the page to sign in")
		}
	})
}

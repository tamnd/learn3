package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// The page Notes has a list for each kind and for each book, and a field for a quick note.
func TestNoteLists(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		const first, second = "section:math/L1/01-lines/01-equations", "section:math/L1/01-lines/02-two-lines"
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/notes").Is(200).Sees("You have no notes yet.").Misses("Understood", "Marked", "Written", "Make a summary")

		// The first line of a quick note is its title when it has only words.
		kim.Press("Save", "text", "Read chapter 2\n\nAnd the exercises.").Is(200).Sees("Read chapter 2", "And the exercises.")
		kim.Press("Save", "text", "$x^2$ is never negative.").Is(200).Sees("is never negative.").Misses("Written")
		kim.Press("Save", "text", " ").Is(422).Sees("A note has a title with a letter or a number in it")

		kim.Ask("/notes/understood", "section", first, "text", "A line is one equation.")
		kim.Ask("/notes/understood", "section", second, "text", "The determinant says it.")
		kim.Ask("/notes/margin", "page", second, "quote", "Two lines", "lang", "en")
		kim.Open("/notes").Sees("All 5", "Understood 2", "Marked 1", "Written 2", "Lines in the plane 3", "1.1 The equation", "1.2 Two lines", "You wrote 2 sentences about what you understood")
		kim.Click("Understood 2").Is(200).Sees("A line is one equation.", "The determinant says it.").Misses("Read chapter 2", "You have no notes yet.")
		kim.Click("Marked 1").Is(200).Sees("Two lines").Misses("The determinant says it.", "Read chapter 2")
		kim.Click("Written 2").Is(200).Sees("Read chapter 2").Misses("The determinant says it.")
		kim.Click("Lines in the plane 3").Is(200).Sees("The determinant says it.", "Make a summary").Misses("Read chapter 2")
		kim.Open("/notes?kind=other").Is(404)
		kim.Open("/notes?book=volume:math/L9").Is(404)

		// A person without notes in a kind can still come to its list.
		lan := enter(t, site, url, "lan", "Lan")
		lan.Open("/notes?kind=marked").Is(200).Sees("There are no notes here.").Misses("Two lines")

		// The page of a note says where it is from and who can see it.
		kim.Open("/notes?kind=marked").ClickOn("Two lines").Is(200).Sees("Who can see this", "Only you.", "Lines in the plane")
		kim.Click("Ask about this").Is(200)
		if got := kim.Value("text"); !strings.HasPrefix(got, "> Two lines") {
			t.Errorf("the question begins with %q", got)
		}
		kim.Open("/notes").Click("Read chapter 2").Misses("Ask about this").Click("Share with a link").Press("Make a link").Click("Back to the note").Sees("Everybody who has the link.").Misses("Only you.")
	})
}

// The sentences of a book become one note, or the start of an article.
func TestSummary(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/notes/summary").Is(200).Sees("At the end of a section you can write one sentence")
		kim.Ask("/notes/understood", "section", "section:math/L1/01-lines/02-two-lines", "text", "The *determinant* says it.")
		kim.Ask("/notes/understood", "section", "section:math/L1/01-lines/01-equations", "text", "A line is one equation.")

		kim.Open("/notes").Click("Make a summary").Is(200).Sees("The determinant says it.")
		if got := kim.Value("title"); got != "What I understood in Lines in the plane" {
			t.Errorf("the title is %q", got)
		}
		kim.Press("Make a note", "take", "").Is(422).Sees("Choose at least one sentence")

		// The order is the order of the book.
		kim.Open("/notes/summary").Press("Make a note").Is(200).Sees("What I understood in Lines in the plane", "1.1 The equation", "A line is one equation.", "1.2 Two lines", "The determinant says it.")
		if at := strings.Index(kim.Text, "A line is one equation."); at < 0 || at > strings.Index(kim.Text, "The determinant says it.") {
			t.Errorf("the sentences are not in the order of the book: %s", kim.Text)
		}
		kim.Open("/notes/summary").Press("Make an article").Is(200)
		if got := kim.Value("text"); !strings.Contains(got, "The *determinant* says it.") {
			t.Errorf("the article begins with %q", got)
		}
		kim.Open("/notes/summary?book=volume:math/L9").Is(404)
		kim.Open("/notes/summary?month=1999-01").Is(404)
		kim.Open("/notes/summary?month=soon").Is(404)
		uitest.NewBrowser(t, url).Open("/notes/summary").Sees("Password")
	})
}

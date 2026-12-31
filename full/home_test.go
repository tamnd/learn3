package full_test

import (
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person without an account sees what the site is, and opens a section from the first page.
func TestHome(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		b := uitest.NewBrowser(t, url)
		b.Open("/").Is(200).Sees("Learn step by step", "Make an account", "Write one sentence").Misses("Read a section", "Books to start with")
		b.Click("Look at all books").Is(200)

		install(t, site)
		b.Open("/").Is(200).Sees("Read a section", "Lines in the plane, 1 min", "Books to start with", "Learn with others").ClickOn("Lines in the plane, 1 min").Is(200).Sees("Lines", "Next").Misses("Mark as read")
		b.Open("/").Click("Make an account").Is(200)

		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/").Is(200).Sees("Hello, Kim", "What do you want to learn?").Misses("Learn step by step")
	})
}

// A site without books has other words, and does not speak of a book.
func TestHomeWithoutBooks(t *testing.T) {
	with(t, full.Options{NoLimits: true, Features: []string{"account", "post"}}, func(t *testing.T, _ *full.Site, url string) {
		uitest.NewBrowser(t, url).Open("/").Is(200).Sees("Write, ask, and learn together").Misses("Write one sentence", "Look at all books")
	})
}

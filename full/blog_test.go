package full_test

import (
	"encoding/json/v2"
	"encoding/xml"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestArticles(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		visitor := uitest.NewBrowser(t, url)
		lan.Open("/articles").Is(200).Sees("There are no articles here yet.")
		lan.Open("/articles/mine").Sees("You have no articles yet.").Click("Write an article")
		lan.Press("Done").Is(200).Sees("You have no articles yet.").Click("Write an article")
		lan.Press("Done", "title", "What is a $k$ line?", "text", "A [[line]] is straight. #lines").Is(200).Sees("A draft. Only you can read it.", "A line is straight.")
		mine := strings.TrimPrefix(lan.URL, url)

		// Only the author sees a draft.
		kim.Open(mine).Is(404)
		visitor.Open(mine).Is(404)
		visitor.Open(mine + "/edit").Sees("Password")
		lan.Open("/articles/mine").Sees("draft")
		visitor.Open("/articles").Is(200).Misses("straight")

		// The form asks for the details. A wrong one leaves the others as they were.
		lan.Open(mine).Click("Publish").Is(200).Sees("This article explains", "Line")
		lan.Press("Publish now", "summary", "All about lines.", "canonical", "no address").Is(422).Sees("This is not an address")
		if got := lan.Value("summary"); got != "All about lines." {
			t.Errorf("the form lost the summary: %q", got)
		}
		lan.Press("Publish now", "canonical", "", "slug", "lines", "about", "concept:math/line", "licence", "CC-BY-4.0").Is(200)
		if lan.URL != url+"/@lan/lines" {
			t.Fatalf("the article is at %s", lan.URL)
		}
		lan.Sees("Lan", "This article explains", "Line", "CC BY").Misses("Report")

		// Everybody can read it, and it is on all pages where a reader looks for it.
		visitor.Open("/@lan/lines").Is(200).Sees("A line is straight.").Misses("Edit")
		visitor.Open(mine).Is(200)
		if visitor.URL != url+"/@lan/lines" {
			t.Errorf("the number leads to %s", visitor.URL)
		}
		visitor.Open("/articles").Sees("All about lines.")
		visitor.Open("/articles?by=lan").Sees("Articles of Lan", "All about lines.")
		visitor.Open("/articles?about=concept:math/line").Is(200).Sees("All about lines.")
		visitor.Open("/articles?about=concept:math/nothing").Is(404)
		visitor.Open("/articles?about=line").Is(404)
		visitor.Open("/@lan").Sees("Posts", "Articles", "All about lines.")
		visitor.Open("/@lan?show=posts").Sees("There is nothing here yet.").Misses("All about lines.")
		visitor.Open("/tags/lines").Sees("All about lines.")
		visitor.Open("/articles?about=concept:math/line").Click("To the concept").Sees("Articles", "All about lines.")
		visitor.Open("/lan/lines").Is(404)
		visitor.Open("/@lan/other").Is(404)
		kim.Open("/articles/followed").Misses("All about lines.")
		kim.Open("/@lan").Press("Follow").Open("/articles/followed").Sees("All about lines.")
		kim.Open("/@lan/lines").Click("Write a post about it").Is(200).Sees("What is a")

		// A change is private until the author publishes it.
		lan.Open(mine).Click("Edit").Press("Done", "text", "A [[line]] never ends.").Is(200).Sees("Readers do not see your last changes yet.", "never ends")
		visitor.Open("/@lan/lines").Sees("is straight").Misses("never ends")
		lan.Click("Publish").Press("Publish the changes", "slug", "what-is-a-line").Is(200).Sees("never ends", "changed on")

		// The old address leads to the new one.
		visitor.Open("/@lan/lines").Is(200).Sees("never ends")
		if visitor.URL != url+"/@lan/what-is-a-line" {
			t.Errorf("the old address leads to %s", visitor.URL)
		}

		// Another device was faster.
		first, second := lan.Open(mine).Click("Edit"), enterAgain(t, url, "lan")
		second.Open(mine+"/edit").Press("Done", "text", "Second.").Is(200)
		first.Press("Done", "text", "First.").Is(409).Sees("The text from the other device", "Second.", "First.")
		first.Press("Done").Is(200).Sees("First.")

		// A moderator reads a report and hides it.
		minh := enter(t, site, url, "minh", "Minh")
		minh.Open("/@lan/what-is-a-line").Click("Report").Is(200).Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Is(200).Sees("Article").Click("What is a $k$ line?").Is(200).Sees("never ends").Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		visitor.Open("/@lan/what-is-a-line").Is(404)

		lan.Open(mine).Press("Make it a draft again").Is(200).Sees("A draft.")
		visitor.Open("/@lan/what-is-a-line").Is(404)
		lan.Click("Delete").Is(200).Click("Keep it").Click("Delete").Press("Delete").Is(200).Sees("You have no articles yet.")
		lan.Open(mine).Is(404)
	})
}

func TestArticleSeries(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		write := func(title, text string, details ...string) {
			t.Helper()
			kim.Open("/articles/new").Press("Done", "title", title, "text", text).Is(200).Click("Publish").Press("Publish now", details...)
		}
		write("One", "First.", "series", "Ten days of $k$")
		kim.Is(200)
		write("Two", "Second.", "series", "Ten days of $k$")
		kim.Is(200).Misses("What was wrong before?")

		// A translation in the same language keeps all values.
		first := strings.TrimPrefix(kim.Open("/@kim/one").Click("Edit").URL, url+"/articles/")
		write("Một", "Bài đầu.", "lang", "en", "translation_of", first, "series", "Vi")
		kim.Is(422).Sees("Both articles have the same language")
		if got := kim.Value("series"); got != "Vi" {
			t.Errorf("the form has the series %q", got)
		}
		kim.Press("Publish now", "lang", "vi", "series", "").Is(200)

		visitor.Open("/@kim/one").Is(200).Sees("Ten days of", "1 of 2", "Also in", "Tiếng Việt", "Next", "Two").Misses("Corrections")
		visitor.Click("Tiếng Việt").Is(200).Sees("Bài đầu.").Click("English").Is(200).Sees("First.")
		visitor.Open("/@kim/two").Sees("2 of 2", "Before:").Click("One").Is(200)

		// The author changes the names and the order.
		kim.Open("/articles/"+first).Click("Ten days of $k$").Is(200).Sees("Your series", "One", "Two")
		kim.PressIn("Two", "Move up", "title", "Two days", "summary", "Slowly.").Is(200)
		kim.Press("Save", "title", "???").Is(422).Sees("A series has a name with a letter or a number in it")
		if got := kim.Value("title"); got != "???" {
			t.Errorf("the form has the title %q", got)
		}
		visitor.Open("/@kim/ten-days-of-k").Is(200).Sees("Two days", "Slowly.", "2 articles").Misses("Edit")
		if visitor.URL != url+"/@kim/two-days" {
			t.Errorf("the old address leads to %s", visitor.URL)
		}
		visitor.Click("Two").Is(200).Sees("1 of 2")
		visitor.Open("/series/12345").Sees("Password")
		other := enter(t, site, url, "lan", "Lan")
		other.Open(strings.TrimPrefix(kim.Open("/@kim/two-days").Click("Edit").URL, url)).Is(404)

		// Without its last article, the series is gone.
		kim.PressIn("Two", "Take out of the series").Is(200).PressIn("One", "Take out of the series").Is(200).Sees("Write an article")
		visitor.Open("/@kim/two-days").Is(404)
	})
}

func TestCorrectedArticle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/articles/new").Press("Done", "title", "Rank", "text", "It is 2.").Is(200).Click("Publish").Press("Publish now").Is(200)
		kim.Click("Edit").Click("Edit").Press("Done", "text", "It is 3.").Is(200).Click("Publish").Sees("What was wrong before?")
		kim.Press("Publish the changes", "correction", "The number was wrong.").Is(200).Sees("Corrections", "The number was wrong.")
	})
}

func TestScheduledArticle(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/articles/new").Press("Done", "title", "Later", "text", "Words.").Is(200).Click("Publish")
		kim.Press("Schedule").Is(422).Sees("Choose a day and a time")
		kim.Press("Schedule", "when", "2001-01-01T10:00").Is(422).Sees("This time is over")
		if got := kim.Value("when"); got != "2001-01-01T10:00" {
			t.Errorf("the form has the time %q", got)
		}
	})
}

// The page has the data that other sites and search engines read.
func TestArticleHead(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/articles/new").Press("Done", "title", `The "best" </script> title`, "text", "One **strong** word.").Is(200).Click("Publish").Press("Publish now", "slug", "best").Is(200)
		resp, err := http.Get(url + "/@kim/best")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		page := string(b)
		for _, want := range []string{`<link rel="canonical" href="` + url + `/@kim/best">`, `<meta property="og:type" content="article">`, `<meta name="description" content="One strong word.">`, `"@type":"Article"`} {
			if !strings.Contains(page, want) {
				t.Errorf("the page has no %s", want)
			}
		}
		if strings.Contains(page, "</script> title") {
			t.Error("a title can end the data")
		}
	})
}

// fetch returns the status, the header and the text of an answer that is no page.
func fetch(t *testing.T, address string, header ...string) (int, http.Header, string) {
	t.Helper()
	q, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		q.Header.Set(header[i], header[i+1])
	}
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return r.StatusCode, r.Header, string(b)
}

func TestFeeds(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		if status, _, text := fetch(t, url+"/articles/atom.xml"); status != http.StatusOK || strings.Contains(text, "<entry>") || !strings.Contains(text, "<updated>2026-01-01T00:00:00Z</updated>") {
			t.Errorf("an empty feed is %d %s", status, text)
		}
		kim.Open("/articles/new").Press("Done", "title", "Một & two", "text", "A [[line]] of $k < 2$ points. #lines\n\n## The proof\n\nAs you see.").Is(200).Click("Publish")
		kim.Press("Publish now", "summary", "Short.", "series", "Days", "canonical", "https://kim.example/one", "licence", "CC-BY-4.0", "about", "concept:math/line").Is(200)
		lan.Open("/articles/new").Press("Done", "title", "Other", "text", "Nothing here.").Is(200).Click("Publish").Press("Publish now").Is(200)
		lan.Open("/articles/new").Press("Done", "title", "Secret draft", "text", "Not ready.").Is(200)

		type link struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		}
		type entry struct {
			Title   string `xml:"title"`
			ID      string `xml:"id"`
			Content string `xml:"content"`
			Summary string `xml:"summary"`
			Links   []link `xml:"link"`
			Tag     struct {
				Term string `xml:"term,attr"`
			} `xml:"category"`
		}
		var f struct {
			ID      string  `xml:"id"`
			Links   []link  `xml:"link"`
			Entries []entry `xml:"entry"`
		}
		read := func(path string) string {
			t.Helper()
			status, header, text := fetch(t, url+path)
			f.Entries, f.Links = nil, nil
			if err := xml.Unmarshal([]byte(text), &f); err != nil || status != http.StatusOK || header.Get("Content-Type") != "application/atom+xml; charset=utf-8" {
				t.Fatalf("%s: %v, %d, %s", path, err, status, text)
			}
			return text
		}
		for path, titles := range map[string]string{
			"/articles/atom.xml":                         "Other, Một & two",
			"/articles/atom.xml?about=concept:math/line": "Một & two",
			"/articles/atom.xml?about=tag:lines":         "Một & two",
			"/articles/atom.xml?about=tag:points":        "",
			"/@kim/atom.xml":                             "Một & two",
			"/@lan/atom.xml":                             "Other",
		} {
			read(path)
			var got []string
			for _, e := range f.Entries {
				got = append(got, e.Title)
			}
			if strings.Join(got, ", ") != titles || f.ID != url+path {
				t.Errorf("%s has the id %s and the articles %q", path, f.ID, got)
			}
		}

		// An article is whole, and all its links work in another place.
		text := read("/@kim/atom.xml")
		e := f.Entries[0]
		for _, part := range []string{"<math", `href="` + url + `/math/concepts/line"`, `href="` + url + `/tags/lines"`, "The proof"} {
			if !strings.Contains(e.Content, part) {
				t.Errorf("the article has no %s: %s", part, e.Content)
			}
		}
		if strings.Contains(e.Content, `href="/`) || e.Summary != "Short." || e.Tag.Term != "lines" || !strings.HasPrefix(e.ID, url+"/articles/") {
			t.Errorf("the entry is %+v", e)
		}
		want := []link{{"alternate", url + "/@kim/m%E1%BB%99t-two"}, {"license", "https://creativecommons.org/licenses/by/4.0/"}, {"canonical", "https://kim.example/one"}}
		if !slices.Equal(e.Links, want) {
			t.Errorf("the links are %+v", e.Links)
		}
		if want := []link{{"self", url + "/@kim/atom.xml"}, {"alternate", url + "/@kim"}}; !slices.Equal(f.Links, want) {
			t.Errorf("the links of the feed are %+v", f.Links)
		}
		if strings.Contains(text, "Secret") {
			t.Error("the feed has a draft")
		}

		// The other form has the same.
		var j struct {
			Version string `json:"version"`
			Self    string `json:"feed_url"`
			Items   []struct {
				ID   string   `json:"id"`
				URL  string   `json:"url"`
				HTML string   `json:"content_html"`
				Tags []string `json:"tags"`
			} `json:"items"`
		}
		_, header, text := fetch(t, url+"/@kim/feed.json")
		if err := json.Unmarshal([]byte(text), &j); err != nil || header.Get("Content-Type") != "application/feed+json; charset=utf-8" {
			t.Fatalf("%v: %s", err, text)
		}
		if j.Version != "https://jsonfeed.org/version/1.1" || j.Self != url+"/@kim/feed.json" || len(j.Items) != 1 || j.Items[0].ID != e.ID || j.Items[0].HTML != e.Content || !slices.Equal(j.Items[0].Tags, []string{"lines"}) {
			t.Errorf("the JSON feed is %+v", j)
		}

		// A reader that asks again gets no text when nothing changed. A new address of the article does not make a new entry.
		if status, _, text := fetch(t, url+"/@kim/feed.json", "If-None-Match", header.Get("ETag")); status != http.StatusNotModified || text != "" {
			t.Errorf("the second answer is %d with %d bytes", status, len(text))
		}
		id := e.ID
		kim.Open("/@kim/một-two").Is(200).Click("Edit").Click("Address and details").Press("Publish the changes", "slug", "two").Is(200)
		read("/@kim/atom.xml")
		if e := f.Entries[0]; e.ID != id || e.Links[0].Href != url+"/@kim/two" {
			t.Errorf("after the change the entry has the id %s and the address %s", e.ID, e.Links[0].Href)
		}

		// The pages say where the feed is.
		for page, feed := range map[string]string{
			"/articles":                         "/articles/atom.xml",
			"/articles?by=lan":                  "/@lan/atom.xml",
			"/articles?about=concept:math/line": "/articles/atom.xml?about=concept%3Amath%2Fline",
			"/@kim/two":                         "/@kim/atom.xml",
			"/@kim":                             "/@kim/atom.xml",
		} {
			if _, _, text := fetch(t, url+page); !strings.Contains(text, `<link rel="alternate" type="application/atom+xml" href="`+feed+`">`) {
				t.Errorf("%s does not name the feed %s", page, feed)
			}
		}
		_, _, text = fetch(t, url+"/@kim/days")
		_, rest, _ := strings.Cut(text, `href="/articles/atom.xml?series=`)
		series, _, _ := strings.Cut(rest, `"`)
		if read("/articles/atom.xml?series=" + series); len(f.Entries) != 1 {
			t.Errorf("the feed of the series has %d entries", len(f.Entries))
		}
		for _, path := range []string{"/@nobody/atom.xml", "/articles/atom.xml?about=concept:math/nothing", "/articles/atom.xml?about=line", "/articles/feed.json?series=12345"} {
			if status, _, _ := fetch(t, url+path); status != http.StatusNotFound {
				t.Errorf("%s is %d", path, status)
			}
		}
	})
}

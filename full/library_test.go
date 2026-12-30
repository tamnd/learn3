package full_test

import (
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
	"github.com/tamnd/learn3/tag"
	"github.com/tamnd/learn3/ui/uitest"
)

// install puts the small pack into the site. The changes are pairs of an old text and a new one, for all files and their names.
func install(t *testing.T, site *full.Site, changes ...string) {
	t.Helper()
	const dir = "../library/pack/testdata/small"
	r := strings.NewReplacer(changes...)
	files := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(dir + "/" + name)
		files[r.Replace(name)] = &fstest.MapFile{Data: []byte(r.Replace(string(b)))}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := pack.Read(files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := site.Library.Add(t.Context(), p, library.AddOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestReader(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		b := uitest.NewBrowser(t, url)
		b.Open("/library").Is(200).Sees("There is no book here yet.")
		b.Open("/math").Is(404).Sees("There is no content for this subject.")
		b.Open("/math/L1").Is(404)
		b.Open("/ref/section:math/L1/01-lines").Is(404)

		install(t, site)

		// With one subject, the library is the page of the subject.
		b.Open("/library").Is(200).Sees("A small book", "Linear algebra", "Lines in the plane", "Text by the learn3 authors, CC0 1.0. Edition 2026.12.27.")
		b.Click("Lines in the plane Year 1").Is(200).Sees("2 sections", "Before you start", "1 Lines", "Introduction", "1.2 Two lines", "Exercises").Misses("Sections that you read", "Go on")
		b.Click("Preface").Is(200).Misses("Previous")
		b.Click("Next: Lines").Is(200).Sees("1 Lines", "is the first figure of geometry").Misses("in English")
		b.Click("line").Is(200).Sees("Definition 1.1 (Line).").Click("Read it in 1.1 The equation ax+by=c").Is(200).Sees("1.1 The equation", "Definition 1.1 (Line).", "(1.1)")
		b.Click("Next: 1.2 Two lines").Is(200).Sees("Theorem 1.2", "Figure 1.1.")
		if kind, status := b.Picture("A blue line and an orange line that cross in the middle"); kind != "image/svg+xml" || status != 200 {
			t.Errorf("the figure is %s with the status %d", kind, status)
		}
		b.Click("Previous: 1.1 The equation ax+by=c").Is(200)

		// The other language, and a section that is only in English.
		b.Press("Tiếng Việt").Is(200).Sees("Phương trình ax+by=c", "Định nghĩa 1.1 (Đường thẳng).", "Bản dịch này là bản nháp.")
		b.Open("/math/L1/01-lines").Is(200).Misses("bản nháp")
		b.Open("/math/L1/01-lines/02-two-lines").Is(200).Sees("Mục này chưa được dịch nên hiển thị bằng tiếng Anh.")
		b.Open("/math").Sees("Một quyển sách nhỏ").Press("Dùng", "lang", "en")

		for _, address := range []string{"/math/L9", "/math/L1/09-none", "/math/concepts/none", "/ref/nothing", "/ref/post:0", "/ref/section:math/L1/none", "/physics", "/math/figures/none.svg"} {
			b.Open(address).Is(404)
		}
	})
}

// twoBooks are the changes for install that put the second section of the small pack into a book of its own, which needs the first book.
var twoBooks = []string{
	"\"counts\": {\"volumes\": 1", "\"counts\": {\"volumes\": 2", `"volumes": ["L1"]`, `"volumes": ["L1", "L2"]`,
	`"state": {"vi": "draft"}},
      {"path": "L1/01-lines/02-two-lines"`, `"state": {"vi": "draft"}}]}]},
{"code": "L2", "title": {"en": "Where lines meet"}, "level": "school", "year": 2, "needs": ["L1"], "chapters": [{"number": "1", "title": {"en": "Points"}, "sections": [
      {"path": "L2/01-lines/02-two-lines"`,
	"L1/01-lines/02-two-lines", "L2/01-lines/02-two-lines", "L1/01-lines/exercises", "L2/01-lines/exercises", "L1/01-lines/works", "L2/01-lines/works",
}

// The page of the books shows what a person can read now, and the page of a book shows how far they are.
func TestBooks(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site, twoBooks...)
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/math").Is(200).Sees("2 books", "Start here", "Where lines meet", "Year 2")
		visitor.Open("/math?ready").Is(200).Sees("Lines in the plane").Misses("Where lines meet")
		visitor.Open("/math?shelf=L").Is(200).Sees("Lines in the plane", "Where lines meet").Misses("Start here")
		visitor.Open("/math?shelf=none").Is(200).Sees("Start here", "Where lines meet")
		visitor.Open("/math/L2").Is(200).Sees("Read this first: L1 Lines in the plane").Misses("1 of 1").Click("Start").Is(200).Sees("Two lines meet in one point")
		if kind, status := visitor.Open("/math").Picture(""); kind != "image/svg+xml" || status != 200 {
			t.Errorf("the cover is %s with the status %d", kind, status)
		}

		// A book that a person began is not in the row, and after its concepts the next book is.
		kim.Open("/math/L1").Click("Start").Is(200).Sees("is the first figure of geometry")
		kim.Open("/math/L1/01-lines/01-equations").Press("Mark as read").Is(200)
		kim.Open("/math?ready").Is(200).Sees("Ready for you", "Where lines meet").Misses("Lines in the plane")
		kim.Open("/math/L1").Is(200).Sees("1 of 1", "1 min read").Misses("Continue", "Start")
		kim.Press("Use", "lang", "vi").Open("/math?ready").Is(200).Sees("Where lines meet")
	})
}

// A hint, a solution and a statement in Lean are one click away, on the page of the item.
func TestItem(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		b := uitest.NewBrowser(t, url)
		b.Open("/math/L1/01-lines/exercises").Is(200).Sees("Exercise 1.1 (Find the point).").Misses("The second equation gives")
		b.Click("Hint").Is(200).Sees("Exercise 1.1 (Find the point).", "Solve the second equation for", "The second equation gives", "Theorem 1.2").Misses("Three lines are given")
		if !strings.HasSuffix(b.URL, "/math/item/exr:meet#hint") {
			t.Errorf("the hint is at %s", b.URL)
		}
		b.Click("Read it in Exercises").Is(200).Sees("Three lines are given")

		b.Open("/math/L1/01-lines/02-two-lines").Click("Lean").Is(200).Sees("Theorem 1.2 (Two lines meet in one point).", "theorem one_point", "Lean has the statement, but no proof yet.", "Small.one_point", "determinant").Misses("Proof.")
		b.Open("/math/item/chk:parallel").Is(200).Sees("Check yourself 1.1.", "Answer", "Two times the first equation is")
		b.Press("Use", "lang", "vi").Open("/math/item/exr:meet").Is(200).Sees("Lời giải", "Phương trình thứ hai cho", "Solve the second equation for")
		b.Open("/math/item/thm:none").Is(404)
		b.Open("/math/item/none").Is(404)
	})
}

// The page of a concept has its definition and the concepts around it.
func TestConcept(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		b := uitest.NewBrowser(t, url)
		b.Open("/math/concepts/line").Is(200).Sees("Definition 1.1 (Line).", "It opens", "The book does not define the grey ones yet.", "Determinant", "Plane", "Exercises for it", "Exercise 1.2").Misses("It needs", "The mark", "in all")
		b.Click("Determinant").Is(200).Sees("It needs", "Line", "The book uses it in", "Theorem 1.2", "Exercise 1.1").Misses("It opens")
		b.Open("/math/concepts/plane").Is(200).Sees("The book does not define this concept yet.", "It needs").Click("Line").Is(200).Sees("Definition 1.1 (Line).")
		b.Open("/ref/concept:math/determinant").Is(200).Sees("It needs")
		b.Press("Use", "lang", "vi").Open("/math/concepts/line").Is(200).Sees("Đường thẳng", "Định nghĩa 1.1 (Đường thẳng).", "Mở đường cho", "Định thức")
	})
}

func TestMap(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		b := uitest.NewBrowser(t, url)
		b.Open("/math/L1").Click("Map of the concepts").Is(200).Sees("1 Lines", "Line", "Determinant").Misses("Plane")
		b.Click("Determinant").Is(200).Sees("It needs").Click("See it on the map").Is(200).Sees("Determinant", "Line").Misses("Plane")
		b.Click("Line").Is(200).Sees("Plane", "The book does not define the grey ones yet.").Click("Go to the page of the concept").Is(200).Sees("Definition 1.1 (Line).")
		b.Open("/ref/concept:math/plane").Click("See it on the map").Is(200).Sees("Plane", "Line")
		for _, address := range []string{"/math/map/L9", "/math/map/concepts/none", "/math/map/"} {
			b.Open(address).Is(404)
		}
		b.Press("Use", "lang", "vi").Open("/math/map/L1").Is(200).Sees("Bản đồ khái niệm", "Đường thẳng", "Định thức")
	})
}

// A post shows the card of what it is about, or of the first thing that its text names.
func TestCardsInPosts(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		visitor.Open("/math/concepts/line").Misses("Write a post about it")
		visitor.Open("/math/item/thm:one-point").Misses("Write a post about it")

		kim.Open("/math/item/thm:one-point").Click("Write a post about it").Is(200).Sees("Theorem 1.2", "Two lines meet in one point", "have exactly one common point")
		kim.Press("Post", "text", "Why must they cross?").Is(200).Sees("Why must they cross?", "Theorem 1.2")
		visitor.Open("/feed").Sees("Two lines meet in one point Theorem 1.2 · Lines in the plane The lines", "have exactly one common point").Click("Two lines meet in one point").Is(200).Sees("1.2 Two lines")
		kim.Open("/math/concepts/plane").Click("Write a post about it").Is(200).Sees("Plane")

		// The name of a concept is small in a sentence and has a capital letter in its card.
		kim.Open("/feed").Press("Post", "text", "Hello @kim, the [[determinant]] of @exr:meet is not zero").Is(200).Sees("the determinant of", "Determinant Lines in the plane")
		if got := kim.ClickIn("Hello", "Determinant Lines in the plane").URL; !strings.HasSuffix(got, "/math/concepts/determinant") {
			t.Errorf("the card leads to %s", got)
		}
		kim.Open("/feed").Press("Post", "text", "I have it\n\n::: spoiler exr:meet\nUse the [[determinant]] here.\n:::").Is(200)
		visitor.Open("/feed").Sees("I have it", "Find the point Exercise 1.1 · Lines in the plane")

		// A person who only chose a language in the browser sees the cards in it.
		visitor.Press("Use", "lang", "vi").Open("/feed").Sees("Định thức", "Tìm giao điểm").Press("Dùng", "lang", "en")

		// A new name of the theorem changes the card and not the post.
		install(t, site, "2026.12.27", "2027.1.5", `"labels": {"thm:lines-meet": "thm:one-point"}`, `"labels": {"thm:one-point": "thm:meet"}`, "thm:one-point", "thm:meet", "Two lines meet in one point", "Lines that cross")
		visitor.Open("/feed").Sees("Why must they cross?").Click("Lines that cross").Is(200).Sees("1.2 Two lines")
		if !strings.HasSuffix(visitor.URL, "#thm:meet") {
			t.Errorf("the card leads to %s", visitor.URL)
		}
	})
}

// The page of a theorem and of a concept shows the posts about it, also the ones from before a new name.
func TestPostsAboutContent(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, visitor := enter(t, site, url, "kim", "Kim"), uitest.NewBrowser(t, url)
		drain := func() {
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		const theorem, concept = "/math/item/thm:one-point", "/math/concepts/determinant"
		visitor.Open(theorem).Misses("Posts about it")
		visitor.Open(concept).Misses("Posts about it")
		visitor.Open(theorem + "?before=0000000000005").Is(200).Misses("Posts about it")
		visitor.Open(theorem + "?before=x").Is(404)

		kim.Open(theorem).Click("Write a post about it").Press("Post", "text", "Why must they cross?").Is(200)
		kim.Open("/feed").Press("Post", "text", "The [[determinant]] of @thm:one-point is not zero").Is(200)
		kim.Open("/feed").Press("Post", "text", "Good morning").Is(200)
		drain()
		visitor.Open(theorem).Sees("Posts about it", "Why must they cross?", "is not zero").Misses("Good morning", "Two lines meet in one point Theorem 1.2 · Lines in the plane")
		visitor.Open(concept).Sees("Posts about it", "is not zero", "Two lines meet in one point Theorem 1.2").Misses("Why must they cross?")

		// Both posts keep their place when the theorem gets a new name, and a post with both names is there once.
		install(t, site, "2026.12.27", "2027.1.5", `"labels": {"thm:lines-meet": "thm:one-point"}`, `"labels": {"thm:one-point": "thm:meet"}`, "thm:one-point", "thm:meet", "Two lines meet in one point", "Lines that cross")
		kim.Open("/feed").Press("Post", "text", "Now @thm:meet, before @thm:one-point").Is(200)
		drain()
		visitor.Open("/math/item/thm:meet").Sees("Why must they cross?", "is not zero", "Now ").Misses("Lines that cross Theorem 1.2 · Lines in the plane")

		// The routes give the same posts.
		for query, want := range map[string]int{"stmt:math/thm:meet": 3, "concept:math/determinant": 1, "concept:math/line": 0} {
			resp, err := http.Get(url + "/api/v1/posts?about=" + query) //nolint:noctx // the test server is here
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Items []struct{} `json:"items"`
			}
			err = json.UnmarshalRead(resp.Body, &got)
			resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK || len(got.Items) != want {
				t.Errorf("%s has %d posts, %d, %v", query, len(got.Items), resp.StatusCode, err)
			}
		}

		// The next page has only the older posts.
		for i := range tag.PageSize {
			kim.Open("/feed").Press("Post", "text", fmt.Sprintf("Question %d of @thm:meet", i)).Is(200)
		}
		drain()
		visitor.Open("/math/item/thm:meet").Sees("Read it in").Misses("Why must they cross?").Click("Older").Is(200).Sees("Why must they cross?").Misses("Read it in").Click("Lines that cross").Is(200).Sees("Read it in")
	})
}

// A new edition gives two things a new name and takes one thing away.
func TestOldAddresses(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		b := uitest.NewBrowser(t, url)
		b.Open("/math/L1/01-lines/02-meeting").Is(200).Sees("1.2 Two lines") // the pack has this old name
		b.Open("/ref/stmt:math/thm:one-point").Is(200).Sees("Theorem 1.2")

		install(t, site, "2026.12.27", "2027.1.5",
			`"labels": {"thm:lines-meet": "thm:one-point"}`, `"labels": {"thm:one-point": "thm:meet"}`,
			`"L1/01-lines/02-meeting": "L1/01-lines/02-two-lines"`, `"L1/01-lines/02-two-lines": "L1/01-lines/02-pairs"`,
			"thm:one-point", "thm:meet", "02-two-lines", "02-pairs")
		for _, address := range []string{"/math/L1/01-lines/02-two-lines", "/math/L1/01-lines/02-meeting", "/math/L1/01-lines/02-pairs", "/ref/section:math/sec:two-lines"} {
			b.Open(address).Is(200).Sees("1.2 Two lines")
		}
		b.Open("/ref/stmt:math/thm:one-point").Is(200).Sees("Theorem 1.2")
		b.Open("/math/item/thm:one-point").Is(200).Sees("Theorem 1.2")
		if !strings.HasSuffix(b.URL, "/math/L1/01-lines/02-pairs#thm:meet") {
			t.Errorf("the old name of the theorem leads to %s", b.URL)
		}

		if _, err := site.Library.Back(t.Context(), "math", nil); err != nil {
			t.Fatal(err)
		}
		b.Open("/math/L1/01-lines/02-pairs").Is(410).Sees("Two lines", "The last edition with it was 2027.1.5.").Click("Go to the contents").Is(200).Sees("A small book")
	})
}

// A browser asks whether a page is still the same, and gets a short answer. A figure stays for a year.
func TestCacheOfTheReader(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		get := func(path, tag string) (int, http.Header) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("If-None-Match", tag)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			return resp.StatusCode, resp.Header
		}
		const page = "/math/L1/01-lines"
		first, h := get(page, "")
		tag := h.Get("ETag")
		if second, _ := get(page, tag); first != 200 || tag == "" || second != 304 {
			t.Errorf("the page has the status %d and the tag %q, and a second request has the status %d", first, tag, second)
		}
		_, h = get("/math/figures/5fcdd66e53837497.svg", "")
		if c := h.Get("Cache-Control"); !strings.Contains(c, "immutable") {
			t.Errorf("the figure has the cache rule %q", c)
		}
		if c := h.Get("Content-Security-Policy"); !strings.Contains(c, "sandbox") {
			t.Errorf("the figure has the policy %q", c)
		}
	})
}

package full_test

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestNotes(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/notes").Is(200).Sees("You have no notes yet.")
		kim.Click("New note").Press("Done", "title", "Rank", "text", "Two pivots. See [[kernel]] and [[line]].").Is(200)
		kim.Sees("Rank", "Two pivots. See kernel and line.", "Saved").Misses("Notes that link here")

		// A link to a note that is not there makes it.
		kim.Click("kernel").Is(200).Press("Done", "text", "All that goes to zero.").Is(200).Sees("Kernel", "Notes that link here", "Two pivots.")
		kim.Click("Rank").Click("kernel").Sees("All that goes to zero.")
		kim.Open("/notes").Sees("Rank", "Kernel").Click("Rank").Click("line").Sees("Definition 1.1 (Line).")

		// Nobody else sees them.
		rank := strings.TrimPrefix(kim.Open("/notes").Click("Rank").URL, url)
		lan.Open("/notes").Misses("Rank")
		lan.Open(rank).Is(404)
		lan.Open(rank + "/edit").Is(404)
		uitest.NewBrowser(t, url).Open("/notes").Sees("Password")

		// The other window has a change in the same place.
		first, second := kim.Open(rank).Click("Edit"), enterAgain(t, url, "kim")
		second.Open(rank+"/edit").Press("Done", "text", "Three pivots.").Is(200).Sees("Three pivots.")
		first.Press("Done", "text", "One pivot.").Is(409).Sees("This note changed on another device, in the same place", "The text from the other device", "Three pivots.", "One pivot.")
		first.Press("Done", "text", "One pivot or three.").Is(200).Sees("One pivot or three.")

		// Old versions.
		kim.Click("Old versions").Is(200).Sees("the note as it is now")
		kim.Open(rank + "/versions/1").Sees("Two pivots.").Press("Use this version").Is(200).Sees("Two pivots.")
		kim.Open(rank + "/versions/99").Is(404)

		kim.Open(rank).Press("Pin").Sees("pinned").Press("Unpin").Misses("pinned")

		// The page of a day. A look at it makes nothing.
		kim.Open("/log/2027-03-01").Is(200).Sees("1 March 2027")
		kim.Open("/notes").Misses("1 March 2027")
		kim.Open("/log/2027-03-01").Press("Done", "text", "Read chapter 2.").Is(200).Sees("1 March 2027", "Read chapter 2.")
		kim.Click("The day after").Sees("2 March 2027").Open("/log/2027-03-01").Sees("Read chapter 2.")
		kim.Open("/log/monday").Is(404)

		// The bin.
		kim.Open(rank).Press("Move to the bin").Is(200).Sees("This note is in the bin.").Misses("Edit")
		kim.Open("/notes").Misses("Rank").Click("Bin").Sees("Rank").Click("Rank").Press("Take it out").Sees("Rank", "Edit").Misses("This note is in the bin.")
		kim.Press("Move to the bin").Open("/notes/bin").Click("Empty the bin").Is(200).Press("Empty the bin").Sees("The bin is empty.")
		kim.Open(rank).Is(404)
		kim.Open("/notes/new").Press("Done").Is(422).Sees("A note has a title with a letter or a number in it")
	})
}

// The notes of one person go out as files, and a zip file with files of another program comes in.
func TestNoteFiles(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim := enter(t, site, url, "kim", "Kim")
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, text := range map[string]string{
			"Vault/Rank.md":     "---\ntags: [exam]\n---\nSee [[kernel]] and [[My plan]].",
			"Vault/My plan.md":  "Later.",
			"Vault/long.md":     strings.Repeat("a", note.MaxText+1),
			"Vault/picture.png": "x",
		} {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		kim.Open("/notes").Click("Files").Is(200).Sees("Bring notes in")
		kim.Attach("files", b.Bytes()).Press("Bring them in").Is(200).Sees("2 notes came in. 1 file is not a note.", "1 file did not come in:", "Vault/long.md", "A note has at most 100000 characters")
		kim.Open("/notes").Sees("Rank", "My plan").Click("Rank").Sees("See kernel and My plan.", "#exam").Click("My plan").Sees("Later.")
		kim.Open("/notes/files").Attach("files", b.Bytes()).Press("Bring them in").Is(200).Sees("0 notes came in. 2 notes were here already.")
		kim.Attach("files", []byte("text")).Press("Bring them in").Is(422).Sees("There is no Markdown file in this.")
		kim.Press("Bring them in").Is(422).Sees("There is no Markdown file in this.")
		uitest.NewBrowser(t, url).Open("/notes/files").Sees("Password")
	})
}

// A link shows one note to everybody who has it, and to nobody else. The moderators can close it after a report.
func TestSharedNote(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan") // kim is a moderator
		lan.Open("/notes/new").Press("Done", "title", "My plan", "text", "Later.").Is(200)
		lan.Open("/notes/new").Press("Done", "title", "Rank", "text", "See [[line]] and [[my plan]].").Is(200)
		rank := strings.TrimPrefix(lan.URL, url)
		kim.Open(rank + "/share").Is(404)
		lan.Click("Share with a link").Is(200).Misses("Links to this note").Sees("for 7 days").Press("Make a link", "days", "7").Is(200).Sees("it cannot be shown again", "Ends on")
		link := strings.TrimPrefix(lan.Copy("copy"), url)
		if !strings.HasPrefix(link, "/n/") {
			t.Fatalf("the link is %q", link)
		}
		lan.Open(rank+"/share").Misses(link, "it cannot be shown again").Sees("Links to this note")

		guest := uitest.NewBrowser(t, url).Open(link).Is(200).Sees("Rank", "See line and my plan.", "Lan", "because you have the link").Misses("Report", "Edit")
		guest.Click("line").Is(200).Sees("Definition 1.1 (Line).")
		guest.Open(rank).Sees("Password")
		guest.Open("/n/WRONG").Is(404).Sees("does not work any more")
		lan.Open(link).Is(200).Misses("Report")

		// The case has the note and not its secret.
		kim.Open(link).Is(200).Click("Report").Is(200).Sees("Rank").Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Click("Rank").Is(200).Sees("Note", "See line and my plan.").Misses(link)
		kim.Press("Save", "kind", "hide", "reason", "This is not a place for pills.").Is(200)
		guest.Open(link).Is(404)
		lan.Open("/moderation").Sees("A moderator hid your text.")
		lan.Open(rank).Is(200).Sees("Rank").Click("Share with a link").Sees("A moderator closed the links of this note").Press("Make a link").Is(403)
		kim.Click("Decided").Click("Rank").Sees("See line and my plan.").Press("Save", "kind", "show", "reason", "It is fine.").Is(200)
		guest.Open(link).Is(200).Sees("Rank")
	})
}

// The script of the editor sends the same form, and gets the version, or the text when it has changes from another device.
func TestSaves(t *testing.T) {
	each(t, func(t *testing.T, _ *full.Site, base string) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Jar: jar}
		send := func(path string, want int, fields ...string) string {
			t.Helper()
			form := url.Values{}
			for i := 0; i < len(fields); i += 2 {
				form.Set(fields[i], fields[i+1])
			}
			r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Part", "1")
			resp, err := client.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != want {
				t.Fatalf("%s: the status is %d, want %d: %s %v", path, resp.StatusCode, want, b, err)
			}
			return string(b)
		}
		type saved struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
			Text    string `json:"text"`
			Merged  bool   `json:"merged"`
			Problem string `json:"problem"`
		}
		read := func(s string) (out saved) {
			t.Helper()
			if err := json.Unmarshal([]byte(s), &out); err != nil {
				t.Fatalf("%v: %s", err, s)
			}
			return out
		}
		send("/signin", 200, "handle", "kim", "password", secret)
		n := read(send("/notes", 200, "title", "Rank", "text", "one\n\ntwo"))
		if n.Version != 1 || n.Text != "" || n.Merged {
			t.Fatalf("the new note is %+v", n)
		}
		at := "/notes/" + n.ID
		send(at, 200, "title", "Rank", "text", "ONE\n\ntwo", "version", "1")
		if a := read(send(at, 200, "title", "Rank", "text", "one\n\nTWO", "version", "1")); a.Text != "ONE\n\nTWO" || !a.Merged || a.Version != 3 {
			t.Errorf("the joined note is %+v", a)
		}
		if a := read(send(at, 409, "title", "Rank", "text", "eins", "version", "1")); !strings.Contains(a.Problem, "another device") {
			t.Errorf("the problem is %+v", a)
		}
		if a := read(send("/notes", 422, "title", "?")); a.Problem == "" {
			t.Errorf("the problem is %+v", a)
		}
		// The preview shows where a link goes.
		if a := send("/notes/preview", 200, "text", "[[rank]] and [[kernel]]"); !strings.Contains(a, `href="`+at+`"`) || !strings.Contains(a, `class="ref new"`) {
			t.Errorf("the preview is %s", a)
		}
		// A note of the largest size fits.
		send("/notes", 200, "title", "Long", "text", strings.Repeat("ộ", note.MaxText))
	})
}

func enterAgain(t *testing.T, url, handle string) *uitest.Browser {
	t.Helper()
	return uitest.NewBrowser(t, url).Open("/signin").Press("Sign in", "handle", handle, "password", secret).Is(200)
}

// A person writes a note on some words of a section. The note is on the pages with the words, also after an edition with other names, and nobody else sees it.
func TestNotesInTheBook(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		const section = "/math/L1/01-lines/02-two-lines"
		uitest.NewBrowser(t, url).Open(section).Is(200).Misses("Write a note")
		uitest.NewBrowser(t, url).Open("/math/item/thm:one-point").Is(200).Misses("Write a note")

		kim.Open(section).Press("Save", "block", "thm:one-point", "quote", "Two lines $a$", "lang", "en", "text", "Not when they are *parallel*.").Is(200).Sees("Not when they are parallel.")
		kim.Open(section).Press("Save", "block", "thm:nothing", "text", "No.").Is(422)
		kim.Open(section).Press("Save", "quote", "Two", "text", "On the section.").Is(200)
		kim.Open(section).Sees("Your notes", "Not when they are parallel.", "On the section.")
		lan.Open(section).Misses("Not when they are parallel.")

		// The page of the theorem has it too, and a form for a note about all of it.
		kim.Open("/math/item/thm:one-point").Sees("Your notes", "Not when they are parallel.").Misses("On the section.")
		kim.Click("Write a note about it").Is(200).Sees("On Two lines meet in one point").Press("Done", "text", "A whole note.").Is(200)
		kim.Sees("Two lines meet in one point", "A whole note.").ClickOn("Two lines meet in one point").Is(200).Sees("A whole note.")
		kim.Open("/math/concepts/line").Click("Write a note about it").Press("Done", "title", "My lines", "text", "Straight.").Is(200)
		kim.Open("/math/concepts/line").Sees("My lines", "Straight.")
		kim.Open("/notes/new?ref=stmt:math/thm:nothing").Is(422)
		kim.Open("/notes/new?ref=nothing").Is(404)

		install(t, site, "2026.12.27", "2027.1.5",
			`"labels": {"thm:lines-meet": "thm:one-point"}`, `"labels": {"thm:one-point": "thm:meet"}`,
			`"L1/01-lines/02-meeting": "L1/01-lines/02-two-lines"`, `"L1/01-lines/02-two-lines": "L1/01-lines/02-pairs"`,
			"thm:one-point", "thm:meet", "02-two-lines", "02-pairs")
		kim.Open("/math/L1/01-lines/02-pairs").Sees("Not when they are parallel.", "On the section.", "A whole note.")
		kim.Open("/math/item/thm:meet").Sees("Not when they are parallel.")

		// A note goes away on the page where it is.
		kim.Press("Delete").Is(200).Sees("This note is in the bin.")
	})
}

func TestPublishNote(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/notes/new").Press("Done", "title", "My map", "text", "Secret.").Is(200)
		kim.Open("/notes/new").Press("Done", "title", "On lines", "text", "A [[line]] as on [[my map]].").Is(200)
		note := strings.TrimPrefix(kim.URL, url)
		kim.Click("Make a post").Is(200)
		if got := kim.Value("text"); got != "A [[line]] as on my map." {
			t.Errorf("the form of the post has %q", got)
		}
		kim.Press("Post").Is(200)
		lan.Open("/@kim").Sees("A line as on my map.")
		kim.Open(note).Click("Make an article").Is(200)
		if title, text := kim.Value("title"), kim.Value("text"); title != "On lines" || text != "A [[line]] as on my map." {
			t.Errorf("the form of the article has %q and %q", title, text)
		}
		// The form makes nothing by itself.
		kim.Open("/articles/mine").Sees("You have no articles yet.")
		x := strings.TrimPrefix(note, "/notes/")
		lan.Open("/articles/new?from=" + x).Is(404)
		lan.Open("/posts/new?from=" + x).Is(404)
		lan.Open("/posts/new?from=x").Is(404)
	})
}

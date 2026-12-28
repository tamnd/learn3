package full_test

import (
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

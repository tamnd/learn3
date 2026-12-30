package ui_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3/cover"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ui"
)

// look shows data on a page of its own and returns the HTML and the status.
func look(t *testing.T, main, lang string, data any) (string, int) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	u, err := ui.New(ui.Options{People: people, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	web, err := u.Web("book", files(map[string]string{"pages/book.html": `{{define "title"}}{{t "notes"}}{{t "count" 1}}{{t "hello" 1 2}}{{end}}{{define "main"}}` + main + `{{end}}`}))
	if err != nil {
		t.Fatal(err)
	}
	m := httpx.New(httpx.Options{Log: log, ErrorPage: u.ErrorPage})
	u.Routes(m)
	m.Page("GET /book", func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "book", data) })
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/book", nil)
	r.Header.Set("Accept-Language", lang)
	m.Handler().ServeHTTP(w, r)
	return w.Body.String(), w.Code
}

func TestTiles(t *testing.T) {
	const main = `<p>{{tiles .Data}}</p>`
	for _, c := range []struct{ states, lang, want string }{
		{"", "en", `<p></p>`},
		{"0", "en", `<p><span class="tiles" role="img" aria-label="1 section"><i class="t0"></i></span></p>`},
		{"31n01", "en", `<p><span class="tiles" role="img" aria-label="5 sections: 1 known, 2 read"><i class="t3"></i><i class="t1"></i><i class="tn"></i><i class="t0"></i><i class="t1"></i></span></p>`},
	} {
		if got, _ := look(t, main, c.lang, c.states); !strings.Contains(got, c.want) {
			t.Errorf("the tiles of %q are not %s in\n%s", c.states, c.want, got)
		}
	}
	if got, _ := look(t, main, "en", strings.Repeat("0", 201)); !strings.Contains(got, `class="tiles many"`) {
		t.Error("the tiles of a very long book are not small")
	}
	if _, status := look(t, main, "en", "05"); status != http.StatusInternalServerError {
		t.Errorf("a state that does not exist gives the status %d", status)
	}
}

func TestCover(t *testing.T) {
	c := ui.Cover{Look: cover.Of("Algebra", "Groups"), Title: "Groups &amp; rings", Plain: "Groups & rings"}
	for part, want := range map[int]string{0: `rings</b></span>`, 40: `<rect width="40" height="1"/>`, 100: `class="whole"`} {
		c.Part = part
		got, _ := look(t, `{{template "cover" .Data}}`, "en", c)
		if !strings.Contains(got, `<img src="`+c.URL()+`" alt=""`) || !strings.Contains(got, `<b>Groups &amp; rings</b>`) || !strings.Contains(got, want) {
			t.Errorf("a book that a person read to %d of 100 has no %s in\n%s", part, want, got)
		}
	}
	for title, want := range map[string]bool{"Groups": false, "Multiplying and Dividing": false, "Đại số tuyến tính": false, "Vectors and Complex Numbers": true, "Differential equations": true, "Numbers, sets and functions for the first year": true} {
		if got := (ui.Cover{Plain: title}).Long(); got != want {
			t.Errorf("the title %q is long: %v", title, got)
		}
	}
	for _, c := range [][3]int{{0, 5, 0}, {1, 100, 4}, {1, 2, 50}, {999, 1000, 99}, {5, 5, 100}, {0, 0, 0}} {
		if got := ui.Percent(c[0], c[1]); got != c[2] {
			t.Errorf("%d of %d is %d of 100, want %d", c[0], c[1], got, c[2])
		}
	}
}

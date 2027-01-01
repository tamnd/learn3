package ui_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"html/template"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ui"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestWords(t *testing.T) { uitest.Words(t, "shell", "../httpx", "../doc/docapi", "../pace") }

func people(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	return map[id.ID]access.Person{ids[0]: {ID: ids[0], Handle: "kim", Name: "Kim <b>"}}, nil
}

func files(pages map[string]string) fstest.MapFS {
	m := fstest.MapFS{
		"words/en.toml": {Data: []byte("notes = \"Notes\"\nhello = \"Hello {0}, read {1}\"\n[count]\none = \"{0} note\"\nother = \"{0} notes\"\n")},
		"words/vi.toml": {Data: []byte("notes = \"Ghi chú\"\nhello = \"Chào {0}, hãy đọc {1}\"\n[count]\nother = \"{0} ghi chú\"\n[errors]\n\"at most %d notes\" = \"nhiều nhất %d ghi chú\"\n")},
	}
	for name, text := range pages {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return m
}

const page = `{{define "title"}}{{t "notes"}}{{end}}{{define "main"}}<h1>{{t "count" .Data.N}}</h1><p>{{t "hello" .Data.Who .Data.Link}}</p>{{template "problem" .}}<input name="n" {{wrong . "n"}}>{{ago .Data.At}} {{date .Data.At}} {{short .Data.At}}{{template "editor" (editor . "Your text" .Data.Text)}}{{end}}`

// site has one page, one form that fails, one page for members and one that breaks.
func site(t *testing.T, user id.ID) *httptest.Server {
	t.Helper()
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	u, err := ui.New(ui.Options{People: people, Now: func() time.Time { return now }, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	web, err := u.Web("note", files(map[string]string{"pages/list.html": page}), ui.Link{URL: "/notes", Word: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	data := struct {
		N    int
		Who  string
		Link any
		At   time.Time
		Text ui.Editor
	}{1234, "<Kim>", "<this>", now.Add(-3 * time.Hour), ui.Editor{Name: "text", Text: "\na < b", Profile: "note", Max: 9}}
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), ErrorPage: u.ErrorPage, Authenticate: func(*http.Request) (access.Viewer, error) {
		return access.Viewer{User: user}, nil
	}})
	u.Routes(m)
	m.Page("GET /notes", func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "list", data) })
	m.Page("POST /notes", func(w http.ResponseWriter, r *http.Request) error {
		return web.Fail(w, r, "list", data, errs.Field("n", "at most %d notes", 5))
	}, httpx.Open())
	m.Page("GET /mine", func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "list", data) }, httpx.Member())
	m.Page("GET /broken", func(http.ResponseWriter, *http.Request) error { return io.ErrUnexpectedEOF })
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	return srv
}

type answer struct {
	StatusCode int
	Header     http.Header
	Cookies    []*http.Cookie
}

func ask(t *testing.T, method, url, body string, head ...string) (answer, string) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i < len(head); i += 2 {
		r.Header.Add(head[i], head[i+1])
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{resp.StatusCode, resp.Header, resp.Cookies()}, string(b)
}

// The links to the rules are at the end of the page of a visitor, and in the menu of a person. The links for moderators and the notice depend on who looks.
func TestLinksAndNotice(t *testing.T) {
	who := access.Viewer{}
	u, err := ui.New(ui.Options{People: people, Log: slog.New(slog.DiscardHandler), Notice: func(r *http.Request) (template.HTML, error) {
		if access.From(r.Context()).Staff {
			return "<p>Read <b>this</b></p>", nil
		}
		return "", nil
	}, Bar: func(r *http.Request) (template.HTML, error) {
		if access.From(r.Context()).Staff {
			return "<b>12 min</b>", nil
		}
		return "", nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	web, err := u.Web("note", files(map[string]string{"pages/list.html": `{{define "title"}}{{t "notes"}}{{end}}{{define "main"}}<h1>{{t "notes"}}</h1>{{end}}`}),
		ui.Link{URL: "/rules", Word: "notes", Foot: true}, ui.Link{URL: "/queue", Word: "notes", Menu: true, Staff: true})
	if err != nil {
		t.Fatal(err)
	}
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), ErrorPage: u.ErrorPage, Authenticate: func(*http.Request) (access.Viewer, error) { return who, nil }})
	m.Page("GET /notes", func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "list", nil) })
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		who   access.Viewer
		staff bool
	}{{access.Viewer{}, false}, {access.Viewer{User: 1}, false}, {access.Viewer{User: 1, Staff: true}, true}} {
		who = c.who
		_, body := ask(t, "GET", srv.URL+"/notes", "")
		from, to := "<footer", "</footer>"
		if c.who.SignedIn() {
			from, to = `<details class="menu me">`, "</details>"
		}
		_, part, _ := strings.Cut(body, from)
		if part, _, _ = strings.Cut(part, to); !strings.Contains(part, `<a href="/rules">Notes</a>`) || strings.Count(body, `href="/rules"`) != 1 {
			t.Errorf("the page of %+v does not have the link one time, in %s:\n%s", c.who, from, body)
		}
		if got := strings.Contains(body, `href="/queue"`); got != c.staff {
			t.Errorf("the link for moderators on the page of %+v is %v", c.who, got)
		}
		if got := strings.Contains(body, "<p>Read <b>this</b></p>"); got != c.staff {
			t.Errorf("the notice on the page of %+v is %v", c.who, got)
		}
		_, line, _ := strings.Cut(body, `<nav class="ups"`)
		line, _, _ = strings.Cut(line, "</nav>")
		if got := strings.Contains(line, "<b>12 min</b>"); got != c.staff {
			t.Errorf("the bar on the page of %+v is %v", c.who, got)
		}
	}
}

func want(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("%q is not in the page:\n%s", p, body)
		}
	}
}

func TestPage(t *testing.T) {
	srv := site(t, 0)
	r, body := ask(t, "GET", srv.URL+"/notes", "")
	want(t, body, `<html lang="en" data-theme="light">`, "<title>Notes | learn3</title>", "1,234 notes", "Hello &lt;Kim&gt;, read &lt;this&gt;", "3 hours ago", "2 January 2027", ">3h</time>", `data-profile="note" data-max="9"`, `aria-label="Your text"`, "\n\na &lt; b</textarea>", `<a href="/notes" aria-current="page"><span>Notes</span></a>`, `href="/signin?next=%2Fnotes"`)
	if csp := r.Header.Get("Content-Security-Policy"); strings.Contains(csp, "unsafe") || !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("the policy is %s", csp)
	}
	for _, inline := range []string{"<style", "style=", "onclick", "<script>"} {
		if strings.Contains(body, inline) {
			t.Errorf("the page has %s, which its policy stops", inline)
		}
	}
	_, body = ask(t, "GET", srv.URL+"/notes", "", "Accept-Language", "fr, vi;q=0.8, en;q=0.5", "Cookie", "theme=dark")
	want(t, body, `<html lang="vi" data-theme="dark">`, "1.234 ghi chú", "Chào", "3 giờ trước", "2 tháng 1, 2027")
}

func TestFormWithAnError(t *testing.T) {
	r, body := ask(t, "POST", site(t, 7).URL+"/notes", "n=9", "Cookie", "lang=vi")
	if r.StatusCode != http.StatusUnprocessableEntity || r.Header.Get("Cache-Control") != "private, no-store" {
		t.Error(r.StatusCode, r.Header)
	}
	want(t, body, `role="alert">Nhiều nhất 5 ghi chú.</p>`, `<input name="n" aria-invalid="true"`, "Kim &lt;b&gt;", `href="/@kim"`, `action="/signout"`)
}

func TestErrorPages(t *testing.T) {
	srv := site(t, 0)
	r, _ := ask(t, "GET", srv.URL+"/mine?a=1&b=2", "")
	if r.StatusCode != http.StatusSeeOther || r.Header.Get("Location") != "/signin?next=%2Fmine%3Fa%3D1%26b%3D2" {
		t.Error(r.StatusCode, r.Header.Get("Location"))
	}
	r, body := ask(t, "GET", srv.URL+"/nothing", "", "Cookie", "lang=vi")
	if r.StatusCode != http.StatusNotFound {
		t.Error(r.StatusCode)
	}
	want(t, body, "Trang này không tồn tại.")
	r, body = ask(t, "GET", srv.URL+"/broken", "")
	if r.StatusCode != http.StatusInternalServerError || strings.Contains(body, "EOF") {
		t.Error(r.StatusCode, body)
	}
	want(t, body, "The server had a problem.", r.Header.Get("X-Request-Id"))
}

func TestShortTime(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	u, err := ui.New(ui.Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	web, err := u.Web("note", fstest.MapFS{
		"words/en.toml": {Data: []byte("")}, "words/vi.toml": {Data: []byte("")},
		"pages/parts/time.html": {Data: []byte(`{{define "time"}}{{short .}}{{end}}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	for ago, text := range map[time.Duration]string{
		0: "now", 59 * time.Second: "now", time.Minute: "1m", 90 * time.Minute: "1h", 47 * time.Hour: "1d", 24 * 8 * time.Hour: "25 December 2026", -time.Hour: "2 January",
	} {
		got, err := web.Part(r, "time", now.Add(-ago))
		if err != nil || !strings.HasSuffix(string(got), ">"+text+"</time>") {
			t.Errorf("%v ago is %s, %v", ago, got, err)
		}
	}
}

func TestLook(t *testing.T) {
	srv := site(t, 0)
	for _, c := range []struct{ back, to string }{{"/notes?a=1", "/notes?a=1"}, {"https://evil.example/", "/"}, {"//evil.example", "/"}, {"/\\evil.example", "/"}, {"", "/"}} {
		r, _ := ask(t, "POST", srv.URL+"/look", url.Values{"lang": {"vi"}, "theme": {"dark"}, "back": {c.back}}.Encode())
		if got := r.Header.Get("Location"); r.StatusCode != http.StatusSeeOther || got != c.to {
			t.Errorf("back %q leads to %q, want %q", c.back, got, c.to)
		}
		if len(r.Cookies) != 2 {
			t.Errorf("the cookies are %v", r.Cookies)
		}
	}
	if r, _ := ask(t, "POST", srv.URL+"/look", "lang=xx&theme=red"); len(r.Cookies) != 0 {
		t.Errorf("a wrong choice makes the cookies %v", r.Cookies)
	}
}

func TestFiles(t *testing.T) {
	srv := site(t, 0)
	_, body := ask(t, "GET", srv.URL+"/notes", "")
	list := regexp.MustCompile(`/assets/[^"]+`).FindAllString(body, -1)
	if len(list) < 5 {
		t.Fatal(list)
	}
	fonts := 0
	for i := 0; i < len(list); i++ {
		r, text := ask(t, "GET", srv.URL+list[i], "")
		if r.StatusCode != http.StatusOK || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
			t.Error(list[i], r.StatusCode)
		}
		if strings.HasSuffix(list[i], ".woff2") {
			fonts++
		}
		if strings.HasSuffix(list[i], ".css") {
			list = append(list, regexp.MustCompile(`/assets/[^")]+`).FindAllString(text, -1)...)
		}
	}
	if fonts != 1 {
		t.Errorf("the page and its styles name %d fonts, and only the one of the formulas is necessary", fonts)
	}
	style := slices.IndexFunc(list, func(f string) bool { return strings.HasSuffix(f, ".css") })
	r, _ := ask(t, "GET", srv.URL+list[style], "", "Accept-Encoding", "gzip")
	if r.Header.Get("Content-Encoding") != "gzip" {
		t.Error("a style comes without compression")
	}
}

func TestAWrongPackageDoesNotStart(t *testing.T) {
	for name, f := range map[string]fstest.MapFS{
		"there is no word nothing":     files(map[string]string{"pages/a.html": `{{define "main"}}{{t "nothing"}}{{end}}`}),
		"there is no file a.js":        files(map[string]string{"pages/a.html": `{{define "head"}}{{asset "a.js"}}{{end}}`}),
		"the word x is in en":          files(map[string]string{"words/en.toml": `x = "y"`, "words/vi.toml": ""}),
		"no words for the language vi": {"words/en.toml": {Data: []byte(`x = "y"`)}},
		"has no text for the number 1": files(map[string]string{"words/en.toml": "[a]\nother = \"{0}\"", "words/vi.toml": "[a]\nother = \"{0}\""}),
		"x must have {0}":              files(map[string]string{"words/en.toml": `x = "%d days"`, "words/vi.toml": `x = "%d"`}),
		"is a word of the shell":       files(map[string]string{"words/en.toml": `menu = "y"`, "words/vi.toml": `menu = "y"`}),
		"names the file b.png":         files(map[string]string{"assets/a.css": "a{background:url(b.png)}"}),
		"two packages have a file":     files(map[string]string{"assets/learn3.js": "1"}),
	} {
		u, err := ui.New(ui.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := u.Web("a", f); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("the error is %v, want one with %q", err, name)
		}
	}
}

func TestAsked(t *testing.T) {
	u, err := ui.New(ui.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ cookie, accept, asked, lang string }{
		{"", "", "", "en"},
		{"vi", "en", "vi", "vi"},
		{"fr", "en-GB, vi;q=0.5", "en", "en"},
		{"", "fr, vi;q=0.8", "vi", "vi"},
		{"", "fr", "", "en"},
		{"", "???", "", "en"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", c.accept)
		r.AddCookie(&http.Cookie{Name: "lang", Value: c.cookie})
		if asked, lang := u.Asked(r), u.Lang(r); asked != c.asked || lang != c.lang {
			t.Errorf("%+v: asked %q, lang %q", c, asked, lang)
		}
	}
}

// The number of new things is beside a link of a signed-in person. An entry with Top is at the top right. On a phone, five links are in the bar, and the others are in the menu.
func TestCountsAndPhoneBar(t *testing.T) {
	who, count := access.Viewer{}, 3
	u, err := ui.New(ui.Options{People: people, Log: slog.New(slog.DiscardHandler), Live: "/stream"})
	if err != nil {
		t.Fatal(err)
	}
	links := []ui.Link{{URL: "/news", Word: "notes", Order: 2, Top: true, Live: "news", Count: func(r *http.Request) (int, error) {
		if !access.From(r.Context()).SignedIn() || r.URL.Path != "/notes" && r.URL.Path != "/badge" {
			t.Errorf("the page %s asks for the number", r.URL)
		}
		return count, nil
	}}}
	for i := range 7 {
		links = append(links, ui.Link{URL: fmt.Sprintf("/p%d", i), Word: "notes", Order: 10 + i})
	}
	web, err := u.Web("note", files(map[string]string{"pages/list.html": `{{define "title"}}{{t "notes"}}{{end}}{{define "main"}}<h1>{{t "notes"}}</h1>{{end}}`}), links...)
	if err != nil {
		t.Fatal(err)
	}
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), ErrorPage: u.ErrorPage, Authenticate: func(*http.Request) (access.Viewer, error) { return who, nil }})
	m.Page("GET /notes", func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "list", nil) })
	u.Routes(m)
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)

	if r, _ := ask(t, "GET", srv.URL+"/badge?of=/news", ""); r.StatusCode != http.StatusSeeOther {
		t.Errorf("a visitor gets the number with the status %d", r.StatusCode)
	}
	_, body := ask(t, "GET", srv.URL+"/notes", "")
	if strings.Contains(body, "new things") || strings.Contains(body, "data-live") {
		t.Errorf("a visitor sees a number:\n%s", body)
	}
	who = access.Viewer{User: 1}
	_, body = ask(t, "GET", srv.URL+"/notes", "")
	want(t, body, `<body data-live="/stream" data-asks-zone>`, `<a href="/news" data-live="news" title="Notes">`, `<b class="badge"><span class="hide">3 new things</span></b>`, `<li><a href="/p4">`, `<li class="spare"><a href="/p5">`)
	if got := strings.Count(body, `<li class="spare"><a href="/p`); got != 4 {
		t.Errorf("%d entries for the menu, want two in the bar and two in the menu", got)
	}
	count = 120
	_, body = ask(t, "GET", srv.URL+"/notes", "")
	want(t, body, `<b class="badge"><span class="hide">120 new things</span></b>`)
	if _, body = ask(t, "GET", srv.URL+"/badge?of=/news", ""); body != `<b class="badge"><span class="hide">120 new things</span></b>` {
		t.Errorf("the number alone is %s", body)
	}
	if r, _ := ask(t, "GET", srv.URL+"/badge?of=/p1", ""); r.StatusCode != http.StatusNotFound {
		t.Errorf("an entry without a number has the status %d", r.StatusCode)
	}
	count = 0
	if _, body = ask(t, "GET", srv.URL+"/notes", ""); strings.Contains(body, `class="badge"`) {
		t.Errorf("there is a number for nothing new:\n%s", body)
	}
	if _, body = ask(t, "GET", srv.URL+"/badge?of=/news", ""); body != "" {
		t.Errorf("the number for nothing new is %s", body)
	}
}

// A group has one entry in the bar, with the name of the group. The tabs are on the page of each entry and not on the pages below it. The menu "New" is for a signed-in person.
func TestGroupsAndNew(t *testing.T) {
	who := access.Viewer{}
	u, err := ui.New(ui.Options{People: people, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	web, err := u.Web("note", files(map[string]string{"pages/list.html": `{{define "title"}}{{t "notes"}}{{end}}{{define "main"}}<h1>{{t "notes"}}</h1>{{end}}`}),
		ui.Link{URL: "/a", Word: "notes", Order: 1, Group: "learn"},
		ui.Link{URL: "/b", Word: "notes", Order: 2, Group: "learn", Member: true, Writes: true},
		ui.Link{URL: "/c", Word: "notes", Order: 3},
		ui.Link{URL: "/b/new", Word: "notes", Order: 4, New: true})
	if err != nil {
		t.Fatal(err)
	}
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), ErrorPage: u.ErrorPage, Authenticate: func(*http.Request) (access.Viewer, error) { return who, nil }})
	for _, p := range []string{"/a", "/b", "/b/7", "/c"} {
		m.Page("GET "+p, func(w http.ResponseWriter, r *http.Request) error { return web.Show(w, r, "list", nil) })
	}
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	const here, tabs, new, writes = `<span>Learn</span></a>`, `class="tabs parts"`, `<a href="/b/new">`, `class="menu new here"`
	for _, c := range []struct {
		who       access.Viewer
		path      string
		has, hasn []string
	}{
		{access.Viewer{}, "/a", []string{here}, []string{tabs, new}},
		{access.Viewer{User: 1}, "/a", []string{here, tabs, new}, []string{writes}},
		{access.Viewer{User: 1}, "/b", []string{here, tabs, new, writes}, nil},
		{access.Viewer{User: 1}, "/b/7", []string{`<a href="/a" aria-current="page">`, here, new}, []string{tabs, writes}},
		{access.Viewer{User: 1}, "/c", []string{`<a href="/c" aria-current="page">`, here, new}, []string{tabs, writes, `<a href="/a" aria-current`}},
	} {
		who = c.who
		_, body := ask(t, "GET", srv.URL+c.path, "")
		want(t, body, c.has...)
		for _, no := range c.hasn {
			if strings.Contains(body, no) {
				t.Errorf("the page %s of %+v has %s:\n%s", c.path, c.who, no, body)
			}
		}
	}
}

func TestManifest(t *testing.T) {
	srv := site(t, 0)
	r, body := ask(t, "GET", srv.URL+"/app.webmanifest", "")
	var m struct {
		Name    string `json:"name"`
		Display string `json:"display"`
		Icons   []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
		} `json:"icons"`
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	if r.Header.Get("Content-Type") != "application/manifest+json" || m.Name == "" || m.Display != "standalone" || len(m.Icons) != 4 {
		t.Fatalf("the manifest is %s of the type %s", body, r.Header.Get("Content-Type"))
	}
	for _, icon := range m.Icons {
		r, data := ask(t, "GET", srv.URL+icon.Src, "")
		c, err := png.DecodeConfig(strings.NewReader(data))
		if err != nil || r.StatusCode != http.StatusOK || fmt.Sprintf("%dx%d", c.Width, c.Height) != icon.Sizes {
			t.Errorf("the icon %+v has the size %d x %d, %v", icon, c.Width, c.Height, err)
		}
	}
}

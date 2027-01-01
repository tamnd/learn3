package full_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestCheckParts(t *testing.T) {
	for names, want := range map[string]string{
		"":                                "",
		"account":                         "",
		"account,blog":                    "",
		"blog":                            "blog needs account",
		"account,react":                   "react needs post or blog",
		"account,blog,react,tag":          "",
		"account,blog,list":               "list needs post",
		"account,practice":                "practice needs library",
		"account,progress":                "progress needs library",
		"account,rhythm":                  "rhythm needs progress",
		"account,chat":                    "chat needs group",
		"account,group,meet":              "meet needs group and path",
		"account,library,path,group,meet": "",
		"account,room":                    "room needs group",
		"account,wiki":                    `no feature "wiki"`,
	} {
		var list []string
		if names != "" {
			list = strings.Split(names, ",")
		}
		if err := full.CheckParts(list); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", names, err, want)
		}
	}
	if err := full.CheckParts(full.Parts()); err != nil {
		t.Error(err)
	}
}

// some runs a site with only some features, and returns the features that have tables in the database.
func some(t *testing.T, d *db.DB, features ...string) (site *full.Site, url string, tables []string) {
	t.Helper()
	site, err := full.New(full.Options{DB: d, Log: slog.New(slog.DiscardHandler), Name: "Test site", Insecure: true, NoLimits: true, SignUp: account.Closed, Features: features})
	if err != nil {
		t.Fatal(err)
	}
	list, err := site.App.Migrate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if !slices.Contains(tables, m.Feature) {
			tables = append(tables, m.Feature)
		}
	}
	if _, err := site.Accounts.Add(t.Context(), "kim", "Kim", secret, account.Owner); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(site.App.Handler())
	t.Cleanup(srv.Close)
	return site, srv.URL, tables
}

// A blog has no table of another feature, and a person can write, publish and leave there.
func TestOnlyBlog(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		site, url, tables := some(t, d, "account", "blog")
		slices.Sort(tables)
		if got := strings.Join(tables, " "); got != "access account blog event job once" {
			t.Errorf("the tables are of %s", got)
		}
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/").Is(200).Misses("Notes", "Tags", "Moderation")
		if !strings.HasSuffix(kim.URL, "/articles") {
			t.Errorf("the first page is %s", kim.URL)
		}
		kim.Open("/articles/new").Press("Done", "title", "What a group is", "text", "A **group** has $e$. See @thm:lagrange and #algebra.").Is(200)
		kim.Click("Publish").Press("Publish now").Is(200).Sees("What a group is")
		address := kim.URL

		visitor := uitest.NewBrowser(t, url)
		visitor.Open("/").Is(200).Sees("What a group is", "Sign in")
		visitor.Open(address).Is(200).Sees("A group has").Misses("Report")
		visitor.Open("/@kim").Is(200).Sees("What a group is")
		for _, path := range []string{"/feed", "/notes", "/tags", "/library", "/lists", "/report", "/moderation", "/signup/x"} {
			visitor.Open(path).Is(404)
		}
		if status, _, text := fetch(t, url+"/@kim/atom.xml"); status != http.StatusOK || !strings.Contains(text, "What a group is") {
			t.Errorf("the feed: %d %.200s", status, text)
		}
		person, err := site.Accounts.Find(t.Context(), "kim")
		if err != nil {
			t.Fatal(err)
		}
		if err := site.App.Erase(t.Context(), person); err != nil {
			t.Fatal(err)
		}
		visitor.Open(address).Is(404)
	})
}

// Each feature works with only the features that it needs: the pages in the bar open, and so does the page of a person.
func TestSomeParts(t *testing.T) {
	for _, features := range []string{"account", "account,library", "account,note", "account,note,blog", "account,post", "account,post,list,moderate", "account,blog,tag,react", "account,post,library,tag", "account,library,note,moderate", "account,group", "account,group,chat", "account,group,discuss", "account,group,chat,discuss,search", "account,group,shelf", "account,group,note,shelf", "account,group,note,blog,discuss,moderate,shelf", "account,direct,chat", "account,direct,chat,notify"} {
		t.Run(features, func(t *testing.T) {
			site, url, _ := some(t, dbtest.SQLite(t), strings.Split(features, ",")...)
			kim := enter(t, site, url, "kim", "Kim")
			kim.Open("/").Is(200)
			kim.Open("/@kim").Is(200)
			for page, needs := range map[string]string{"/feed": "post", "/articles": "blog", "/notes": "note", "/library": "library", "/tags": "tag", "/lists": "list", "/groups": "group", "/direct": "direct", "/moderation": "moderate"} {
				want := http.StatusNotFound
				if strings.Contains(features, needs) {
					want = http.StatusOK
				}
				kim.Open(page).Is(want)
			}
		})
	}
}

// One person on their own computer: no sign-in, and nothing for a page of another site.
func TestSingle(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		site, err := full.New(full.Options{DB: d, Log: slog.New(slog.DiscardHandler), Name: "Test site", Single: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := site.App.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := site.Accounts.Add(t.Context(), "kim", "Kim", secret, account.Owner); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(site.App.Handler())
		t.Cleanup(srv.Close)

		me := uitest.NewBrowser(t, srv.URL)
		me.Open("/").Is(200).Sees("Today", "Learn", "Notes", "Progress").Misses("Sign in", "Sign out", "People", "Feed", "Articles", "Tags", "Lists", "Reports")
		me.Open("/notes/new").Press("Done", "title", "Mine", "text", "Only for me. #rank").Is(200).Sees("Only for me.").Misses("Report", "Make a post", "Make an article")
		me.Open("/settings").Is(200).Sees("API tokens").Misses("Invites", "Security", "Leave").Press("Save", "name", "Kim Le").Is(200).Sees("Kim Le")
		me.Open("/settings/tokens").Is(200)
		// Nobody has to choose who can see the books.
		me.Open("/learn").Is(200).Misses("Only you see")
		me.Open("/@kim").Is(200).Sees("There are no books here yet").Misses("Only you see")
		for _, path := range []string{"/settings/security", "/settings/invites", "/settings/leave", "/settings/people"} {
			me.Open(path).Is(404)
		}

		ask := func(host string, header ...string) int {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/notes", nil)
			r.Host, r.RemoteAddr = host, "127.0.0.1:5000"
			for i := 0; i < len(header); i += 2 {
				if header[i] == "from" {
					r.RemoteAddr = header[i+1]
				} else {
					r.Header.Set(header[i], header[i+1])
				}
			}
			w := httptest.NewRecorder()
			site.App.Handler().ServeHTTP(w, r)
			return w.Code
		}
		for _, host := range []string{"localhost:4330", "LOCALHOST", "127.0.0.1:4330", "127.0.0.2", "[::1]:4330", "[::1]"} {
			if got := ask(host); got != http.StatusOK {
				t.Errorf("%s: %d", host, got)
			}
		}
		for _, host := range []string{"evil.example:4330", "localhost.evil.example", "127.0.0.1.evil.example", "192.168.1.5:4330", ""} {
			if got := ask(host); got != http.StatusForbidden {
				t.Errorf("%q: %d", host, got)
			}
		}
		for _, h := range [][]string{{"from", "192.168.1.7:5000"}, {"X-Forwarded-For", "203.0.113.4"}, {"Forwarded", "for=203.0.113.4"}} {
			if got := ask("localhost", h...); got != http.StatusForbidden {
				t.Errorf("%v: %d", h, got)
			}
		}
		if got := ask("localhost", "Authorization", "Bearer wrong"); got == http.StatusOK {
			t.Errorf("a wrong token: %d", got)
		}

		// With a second person nobody knows who asks.
		if _, err := site.Accounts.Add(t.Context(), "lan", "Lan", secret, account.Member); err != nil {
			t.Fatal(err)
		}
		if got := ask("localhost"); got != http.StatusConflict {
			t.Errorf("two people: %d", got)
		}
	})
}

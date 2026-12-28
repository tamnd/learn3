package blogapi_test

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/blog"
	"github.com/tamnd/learn3/blog/blogapi"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/httpx"
)

type answer struct {
	Token   string   `json:"token"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	State   string   `json:"state"`
	URL     string   `json:"url"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
	Field   string   `json:"field"`
	Version int      `json:"version"`
	Items   []answer `json:"items"`

	Articles    []answer `json:"articles"`
	Series      string   `json:"series"`
	SeriesID    string   `json:"series_id"`
	Corrections []answer `json:"corrections"`
	Part        struct {
		N    int     `json:"n"`
		Next *answer `json:"next"`
	} `json:"part"`
}

func TestRoutes(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		people, err := account.New(d, account.Options{SignUp: account.Open})
		if err != nil {
			t.Fatal(err)
		}
		articles, err := blog.New(d, blog.Options{People: people, Newcomers: &blog.Newcomers{}})
		if err != nil {
			t.Fatal(err)
		}
		api := accountapi.New(people, accountapi.Options{})
		app, err := learn3.New(learn3.Config{DB: d, Log: slog.New(slog.DiscardHandler), HTTP: httpx.Options{Authenticate: api.Authenticate}}, people, api, articles, blogapi.New(articles))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		raw := func(token, route, body string, want int) []byte {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1"+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			if token != "" {
				r.Header.Set("Authorization", "Bearer "+token)
			}
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil || resp.StatusCode != want {
				t.Fatalf("%s: the status is %d, want %d: %s %v", route, resp.StatusCode, want, b, err)
			}
			return b
		}
		do := func(token, route, body string, want int) (out answer) {
			t.Helper()
			if b := raw(token, route, body, want); len(b) > 0 {
				if err := json.Unmarshal(b, &out); err != nil {
					t.Fatalf("%s: %v: %s", route, err, b)
				}
			}
			return out
		}
		signUp := func(handle string) string {
			return do("", "POST /account/signup", `{"handle":"`+handle+`","password":"a long secret of nobody","year":1990}`, 201).Token
		}
		kim, lan := signUp("kim"), signUp("lan")

		do("", "GET /drafts", "", 401)
		a := do(kim, "POST /drafts", `{"title":"Rank","text":"Two $x$ pivots. #algebra","lang":"en"}`, 201)
		at := "/drafts/" + a.ID
		do(lan, "GET "+at, "", 404)
		do(lan, "PATCH "+at, `{"version":1,"text":"x"}`, 404)
		do(lan, "POST "+at+"/publish", `{"version":1}`, 404)
		do(lan, "DELETE "+at, "", 404)
		do("", "GET /articles/"+a.ID, "", 404)
		if a := do(kim, "PATCH "+at, `{"version":1,"licence":"mine"}`, 422); a.Field != "licence" {
			t.Errorf("the wrong field is %q", a.Field)
		}
		do(kim, "PATCH "+at, `{"version":1,"licence":"CC-BY-4.0"}`, 200)
		do(kim, "POST "+at+"/publish", `{"version":1}`, 409)
		if a := do(kim, "POST "+at+"/publish", `{"version":2,"at":"2020-01-01T00:00:00Z"}`, 422); a.Field != "at" {
			t.Errorf("the wrong field is %q", a.Field)
		}
		later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		if a := do(kim, "POST "+at+"/publish", `{"version":2,"at":"`+later+`"}`, 200); a.State != "scheduled" || a.URL != "" {
			t.Errorf("the planned article is %+v", a)
		}
		if a := do(kim, "POST "+at+"/publish", `{"version":2}`, 200); a.State != "published" || a.URL != "/@kim/rank" {
			t.Errorf("the public article is %+v", a)
		}
		if a := do("", "GET /articles/"+a.ID, "", 200); a.Title != "Rank" || !strings.Contains(a.HTML, "pivots") {
			t.Errorf("a visitor gets %+v", a)
		}
		for query, want := range map[string]int{"": 1, "?by=kim": 1, "?by=lan": 0, "?about=tag:algebra": 1, "?about=concept:math/rank": 0} {
			if a := do("", "GET /articles"+query, "", 200); len(a.Items) != want {
				t.Errorf("the list %q is %+v", query, a.Items)
			}
		}
		do("", "GET /articles?by=nobody", "", 404)
		do("", "GET /articles?followed=true", "", 401)
		do(lan, "GET /articles?followed=true", "", 200)
		if a := do(kim, "GET /drafts", "", 200); len(a.Items) != 1 || a.Items[0].Text != "" {
			t.Errorf("the articles of kim are %+v", a.Items)
		}

		// A series, a correction and a translation.
		b := do(kim, "POST /drafts", `{"title":"Hạng","text":"Hai.","lang":"vi","series":"Ten days","translation_of":"`+a.ID+`"}`, 201)
		do(kim, "POST /drafts/"+b.ID+"/publish", `{"version":1}`, 200)
		if a := do(kim, "PATCH "+at, `{"version":2,"series":"Ten days","text":"Three pivots."}`, 200); a.Series != "Ten days" || a.SeriesID != do(kim, "GET /drafts/"+b.ID, "", 200).SeriesID {
			t.Errorf("the draft is %+v", a)
		} else {
			b.SeriesID = a.SeriesID
		}
		do(kim, "POST "+at+"/publish", `{"version":3,"correction":"It is three."}`, 200)
		set := "/series/" + b.SeriesID
		if x := do("", "GET "+set, "", 200); len(x.Articles) != 2 || x.Articles[0].ID != b.ID || x.URL != "/@kim/ten-days" {
			t.Errorf("the series is %+v", x)
		}
		do(lan, "PATCH "+set, `{"title":"Mine"}`, 404)
		do("", "PATCH "+set, `{"title":"Mine"}`, 401)
		if x := do(kim, "PATCH "+set, `{"title":"Two days","articles":["`+a.ID+`","`+b.ID+`"]}`, 200); len(x.Articles) != 2 || x.Articles[0].ID != a.ID || x.URL != "/@kim/two-days" {
			t.Errorf("the new order is %+v", x)
		}
		if a := do("", "GET /articles/"+a.ID, "", 200); len(a.Corrections) != 1 || a.Part.N != 1 || a.Part.Next == nil || a.Part.Next.URL != "/@kim/h%E1%BA%A1ng" {
			t.Errorf("the article is %+v", a)
		}
		if l := do(kim, "GET /series", "", 200); len(l.Items) != 1 || l.Items[0].Title != "Two days" {
			t.Errorf("the series are %+v", l)
		}
		do("", "GET /series", "", 401)
		do(kim, "DELETE /drafts/"+b.ID, "", 204)
		if a := do(kim, "POST "+at+"/unpublish", `{}`, 200); a.State != "draft" {
			t.Errorf("the article is %+v", a)
		}
		do("", "GET /articles/"+a.ID, "", 404)
		do(kim, "DELETE "+at, "", 204)
		do(kim, "GET "+at, "", 404)
	})
}

package noteapi_test

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/note"
	"github.com/tamnd/learn3/note/noteapi"
)

type answer struct {
	Token   string   `json:"token"`
	ID      string   `json:"id"`
	Secret  string   `json:"secret"`
	Title   string   `json:"title"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	HTML    string   `json:"html"`
	Field   string   `json:"field"`
	Version int      `json:"version"`
	Merged  bool     `json:"merged"`
	Items   []answer `json:"items"`
}

func TestRoutes(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		people, err := account.New(d, account.Options{SignUp: account.Open})
		if err != nil {
			t.Fatal(err)
		}
		notes, err := note.New(d, note.Options{People: people})
		if err != nil {
			t.Fatal(err)
		}
		api := accountapi.New(people, accountapi.Options{})
		app, err := learn3.New(learn3.Config{DB: d, Log: slog.New(slog.DiscardHandler), HTTP: httpx.Options{Authenticate: api.Authenticate}}, people, api, notes, noteapi.New(notes))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		raw := func(token, route, kind, body string, want int) []byte {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1"+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", kind)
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
			if b := raw(token, route, "application/json", body, want); len(b) > 0 {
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

		do("", "GET /notes", "", 401)
		if a := do(kim, "POST /notes", `{"title":"?"}`, 422); a.Field != "title" {
			t.Errorf("the wrong field is %q", a.Field)
		}
		n := do(kim, "POST /notes", `{"title":"Rank","text":"one\n\ntwo [[kernel]]"}`, 201)
		if !strings.Contains(n.HTML, `<a class="ref new" href="/notes/new?title=Kernel">`) {
			t.Errorf("the HTML is %s", n.HTML)
		}
		at := "/notes/" + n.ID
		do(lan, "GET "+at, "", 404)
		do(lan, "PATCH "+at, `{"version":1,"text":"x"}`, 404)
		do(lan, "DELETE "+at, "", 404)
		do(kim, "PATCH "+at, `{"version":1,"text":"ONE\n\ntwo [[kernel]]"}`, 200)
		if a := do(kim, "PATCH "+at, `{"version":1,"text":"one\n\nTWO [[kernel]]"}`, 200); a.Text != "ONE\n\nTWO [[kernel]]" || !a.Merged || a.Version != 3 {
			t.Errorf("the joined note is %+v", a)
		}
		do(kim, "PATCH "+at, `{"version":1,"text":"eins"}`, 409)
		if a := do(kim, "GET "+at+"/versions", "", 200); len(a.Items) != 2 {
			t.Errorf("the versions are %+v", a.Items)
		}
		if a := do(kim, "GET "+at+"/versions/1", "", 200); a.Text != "one\n\ntwo [[kernel]]" {
			t.Errorf("version 1 is %+v", a)
		}
		k := do(kim, "PUT /notes/days/2027-03-01", "", 200)
		if k.Kind != "log" {
			t.Errorf("the page of a day is %+v", k)
		}
		do(kim, "PUT /notes/days/monday", "", 422)
		if a := do(kim, "GET /notes?kind=log", "", 200); len(a.Items) != 1 || a.Items[0].ID != k.ID {
			t.Errorf("the pages of days are %+v", a.Items)
		}
		kernel := do(kim, "POST /notes", `{"title":"Kernel"}`, 201)
		if a := do(kim, "GET /notes/"+kernel.ID+"/links", "", 200); len(a.Items) != 1 || a.Items[0].ID != n.ID {
			t.Errorf("the links back are %+v", a.Items)
		}
		if a := do(kim, "GET /notes/named?name=kernel", "", 200); a.ID != kernel.ID {
			t.Errorf("the note with the name is %+v", a)
		}
		do(lan, "POST "+at+"/shares", `{}`, 404)
		do(kim, "POST "+at+"/shares", `{"ends":"2020-01-01T00:00:00Z"}`, 422)
		share := do(kim, "POST "+at+"/shares", `{}`, 201)
		if a := do("", "GET /shared/"+share.Secret, "", 200); a.Title != "Rank" || a.Text != "" || a.HTML == "" {
			t.Errorf("the shared note is %+v", a)
		}
		if a := do(kim, "GET "+at+"/shares", "", 200); len(a.Items) != 1 || a.Items[0].ID != share.ID || a.Items[0].Secret != "" {
			t.Errorf("the links are %+v", a.Items)
		}
		do(kim, "DELETE "+at+"/shares/"+share.ID, "", 204)
		do("", "GET /shared/"+share.Secret, "", 404)
		do(kim, "DELETE "+at, "", 204)
		if a := do(kim, "GET /notes", "", 200); len(a.Items) != 2 {
			t.Errorf("the list is %+v", a.Items)
		}
		if a := do(kim, "GET /notes?bin=true", "", 200); len(a.Items) != 1 {
			t.Errorf("the bin is %+v", a.Items)
		}
		if a := do(kim, "POST "+at+"/restore", "", 200); a.Title != "Rank" {
			t.Errorf("the note from the bin is %+v", a)
		}

		// All notes of one person go to another one.
		zipped := string(raw(kim, "GET /notes/export", "", "", 200))
		if a := do(lan, "GET /notes", "", 200); len(a.Items) != 0 {
			t.Errorf("the list is %+v", a.Items)
		}
		if a := string(raw(lan, "POST /notes/import", "application/zip", zipped, 200)); !strings.HasPrefix(a, `{"added":3,"there":0,"other":0,"notes":[{"path":"rank.md","id":"`) || !strings.HasSuffix(a, `}],"skipped":[]}`) {
			t.Errorf("the import says %s", a)
		}
		if a := do(lan, "GET /notes/named?name=rank", "", 200); a.Text != "ONE\n\nTWO [[kernel]]" || a.Version != 3 {
			t.Errorf("the note came as %+v", a)
		}
		raw(lan, "POST /notes/import", "application/zip", "PK\x03\x04", 422)
		raw(lan, "POST /notes/import", "application/zip", "", 422)
		raw("", "POST /notes/import", "application/zip", zipped, 401)
	})
}

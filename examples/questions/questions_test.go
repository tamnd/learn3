package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/id"
)

func TestQuestions(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		app, err := open(t.Context(), d)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(login(app.Handler()))
		defer srv.Close()
		call := func(method, path, user, body string) (int, string) {
			t.Helper()
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-User", user)
			resp, err := srv.Client().Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode, string(b)
		}
		const path = "/api/v1/questions"
		ann := id.ID(7).String()
		about := path + "?about=" + url.QueryEscape("concept:math/rank")

		if code, body := call("POST", path, "", `{"about":"concept:math/rank","text":"Why?"}`); code != http.StatusUnauthorized {
			t.Errorf("a visitor asks: %d %s", code, body)
		}
		if code, body := call("POST", path, ann, `{"about":"concept:math/rank","text":"Why is $\\frac{1$ here?"}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, "line 1") {
			t.Errorf("a wrong formula: %d %s", code, body)
		}
		if code, body := call("POST", path, ann, `{"about":"concept:math/rank","text":"Why is the rank at most $n$?"}`); code != http.StatusCreated || !strings.Contains(body, "math") {
			t.Errorf("a question: %d %s", code, body)
		}
		if code, body := call("GET", about, "", ""); code != http.StatusOK || !strings.Contains(body, "at most $n$") {
			t.Errorf("the list: %d %s", code, body)
		}
		var zip bytes.Buffer
		if err := app.Export(t.Context(), 7, &zip); err != nil || !strings.Contains(zip.String(), "question/questions.json") {
			t.Errorf("the export has no questions: %v", err)
		}
		if err := app.Erase(t.Context(), 7); err != nil {
			t.Fatal(err)
		}
		if _, body := call("GET", about, "", ""); body != `{"items":[]}` {
			t.Errorf("after the erasure: %s", body)
		}
	})
}

package practiceapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/practice"
	"github.com/tamnd/learn3/practice/practiceapi"
	"github.com/tamnd/learn3/ref"
)

type item struct {
	ID       string `json:"id"`
	Exercise string `json:"exercise"`
	Text     string `json:"text"`
	Version  int    `json:"version"`
	Hint     bool   `json:"hint"`
	Verdict  string `json:"verdict"`
	Items    []item `json:"items"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := practice.New(d, practice.Options{Find: func(_ context.Context, x ref.Ref) (practice.Exercise, error) {
			if x.Key != "math/exr:meet" {
				return practice.Exercise{}, errs.New(errs.NotFound, "there is no such exercise")
			}
			return practice.Exercise{Ref: x, Hint: true}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		practiceapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) (out item) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/practice"+path, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Person", strconv.Itoa(person))
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != status {
				t.Fatalf("%s: the answer is %d %s, want %d", route, resp.StatusCode, b, status)
			}
			if status < 300 && len(b) > 0 {
				if err := json.Unmarshal(b, &out); err != nil {
					t.Fatal(err)
				}
			}
			return out
		}
		const meet = `"exercise":"exercise:math/exr:meet"`
		do(0, "GET ", "", 401)
		do(0, "POST ", `{`+meet+`,"text":"x"}`, 401)
		do(1, "POST ", `{"exercise":"exercise:math/exr:none","text":"x"}`, 404)
		do(1, "POST ", `{`+meet+`,"text":"x","do":"guess"}`, 422)
		a := do(1, "POST ", `{`+meet+`,"text":"The point","do":"hint"}`, 200)
		if a.Version != 1 || !a.Hint || a.Exercise != "exercise:math/exr:meet" {
			t.Fatalf("the attempt is %+v", a)
		}
		do(1, "PUT /"+a.ID+"/verdict", `{"verdict":"right"}`, 409)
		do(1, "POST ", `{`+meet+`,"text":"Another"}`, 409)
		if l := do(1, "GET ?which=open", "", 200); len(l.Items) != 1 || l.Items[0].Text != "" {
			t.Errorf("the open attempts are %+v", l.Items)
		}
		do(1, "POST ", `{`+meet+`,"do":"compare"}`, 200)
		do(2, "GET /"+a.ID, "", 404)
		do(2, "PUT /"+a.ID+"/verdict", `{"verdict":"right"}`, 404)
		if a = do(1, "PUT /"+a.ID+"/verdict", `{"verdict":"wrong"}`, 200); a.Verdict != "wrong" || a.Text != "The point" {
			t.Errorf("the attempt is %+v", a)
		}
		for path, n := range map[string]int{"": 1, "?which=again": 1, "?which=open": 0, "?exercise=exercise:math/exr:meet": 1, "?before=" + a.ID: 0} {
			if l := do(1, "GET "+path, "", 200); len(l.Items) != n {
				t.Errorf("%s has %d attempts, want %d", path, len(l.Items), n)
			}
		}
		do(1, "GET ?which=all", "", 422)
		do(1, "GET ?exercise=x", "", 404)
		do(2, "DELETE /"+a.ID, "", 404)
		do(1, "DELETE /"+a.ID, "", 204)
		do(1, "GET /"+a.ID, "", 404)
	}, event.Migrations, db.Set{Feature: "practice", FS: (*practice.Service)(nil).Migrations()})
}

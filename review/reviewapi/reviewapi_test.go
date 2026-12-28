package reviewapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
	"github.com/tamnd/learn3/review/reviewapi"
)

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		rank := ref.Ref{Kind: ref.Concept, Key: "math/rank"}
		s, err := review.New(d, review.Options{
			Current: func(context.Context, ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				return map[ref.Ref]ref.Ref{rank: rank}, nil
			},
			Faces: func(context.Context, string, ...ref.Ref) (map[ref.Ref]review.Face, error) {
				return map[ref.Ref]review.Face{rank: {Source: rank, Title: "rank", Front: "<p>rank</p>", Back: "<p>The dimension.</p>"}}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		reviewapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int, want ...string) string {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/review"+path, strings.NewReader(body))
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
			for _, w := range want {
				if !strings.Contains(string(b), w) {
					t.Errorf("%s: the answer is %s, want %s in it", route, b, w)
				}
			}
			return string(b)
		}
		do(0, "GET ", "", 401)
		do(0, "POST /cards", `{"sources":["concept:math/rank"]}`, 401)
		do(1, "GET ", "", 200, `"items":[]`, `"undo":false`)
		do(1, "POST /cards", `{"sources":["concept:math/nothing"]}`, 404)
		do(1, "POST /cards", `{"sources":["concept:math/rank"]}`, 200, `"added":1`)
		do(1, "POST /cards", `{"sources":["concept:math/rank"]}`, 200, `"added":0`)
		b := do(1, "GET ", "", 200, `"state":"new"`, `"source":"concept:math/rank"`, `"back":"<p>The dimension.</p>"`, `"minutes":1`)
		card := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(b)
		if card == nil {
			t.Fatalf("the plan %s has no card", b)
		}
		do(1, "POST /answers", `{"answers":[{"card":"`+card[1]+`","grade":"fine","count":0}]}`, 422)
		do(1, "POST /answers", `{"answers":[]}`, 422)
		do(1, "POST /answers", `{"answers":[{"card":"`+card[1]+`","grade":"good","count":0,"took":4000}]}`, 200, `"reps":1`)
		do(1, "GET ?more=true", "", 200, `"undo":true`)
		do(1, "POST /undo", "", 200, `"state":"new"`)
		do(1, "POST /undo", "", 409)
		do(1, "GET /cards", "", 200, card[1])
		do(1, "GET /cards?before="+card[1], "", 200, `"items":[]`)
		do(1, "GET /cards?before=x!", "", 422)
		do(2, "DELETE /cards/"+card[1], "", 404)
		do(1, "DELETE /cards/"+card[1], "", 204)
		do(1, "GET /settings", "", 200, `"minutes":10`)
		do(1, "PUT /settings", `{"minutes":25}`, 200, `"minutes":25`)
		do(1, "PUT /settings", `{"zone":"Europe/Berlin"}`, 200, `"minutes":25`, `"zone":"Europe/Berlin"`)
		do(1, "PUT /settings", `{"minutes":0}`, 422)
	}, db.Set{Feature: "review", FS: (*review.Service)(nil).Migrations()}, event.Migrations)
}

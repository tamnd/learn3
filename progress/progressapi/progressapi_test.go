package progressapi_test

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
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/progress"
	"github.com/tamnd/learn3/progress/progressapi"
	"github.com/tamnd/learn3/ref"
)

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		rank := ref.Ref{Kind: ref.Concept, Key: "math/rank"}
		s, err := progress.New(d, progress.Options{
			Section: func(_ context.Context, x ref.Ref) (progress.Section, error) {
				if x.Key != "math/A1/01-lines" {
					return progress.Section{}, errs.New(errs.NotFound, "there is no such section")
				}
				return progress.Section{Ref: x, Concepts: []ref.Ref{rank}}, nil
			},
			Ties: func(context.Context, ref.Ref) ([]progress.Tie, error) { return nil, nil },
			Current: func(_ context.Context, refs ...ref.Ref) (map[ref.Ref]ref.Ref, error) {
				return map[ref.Ref]ref.Ref{rank: rank}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		progressapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int, want ...string) string {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/progress/"+path, strings.NewReader(body))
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
		const lines = `{"section":"section:math/A1/01-lines"}`
		do(0, "GET sections", "", 401)
		do(0, "PUT sections", lines, 401)
		do(0, "GET concepts", "", 401)
		do(1, "PUT sections", `{"section":"section:math/A9"}`, 404)
		do(1, "PUT sections", lines, 204)
		do(1, "GET sections", "", 200, `"section":"section:math/A1/01-lines"`)
		do(1, "GET concepts", "", 200, `"ref":"concept:math/rank"`, `"state":"met"`)
		b := do(1, "GET concepts?concept=concept:math/rank", "", 200, `"kind":"read"`, `"score":1`)
		do(1, "GET concepts?concept=rank", "", 404)
		evidence := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(b)
		if evidence == nil {
			t.Fatalf("the concept %s has no evidence", b)
		}
		do(2, "DELETE evidence/"+evidence[1], "", 404)
		do(1, "DELETE evidence/"+evidence[1], "", 204)
		do(1, "GET concepts", "", 200, `"items":[]`)
		do(1, "PUT concepts", `{"concept":"concept:math/rank","answer":"can"}`, 200, `"state":"practised"`, `"kind":"said"`)
		do(1, "PUT concepts", `{"concept":"concept:math/rank","answer":"all"}`, 422)
		do(1, "DELETE sections?section=lines", "", 404)
		do(1, "DELETE sections?section=section:math/A1/01-lines", "", 204)
		do(1, "GET sections", "", 200, `"items":[]`)
	}, db.Set{Feature: "progress", FS: (*progress.Service)(nil).Migrations()}, event.Migrations)
}

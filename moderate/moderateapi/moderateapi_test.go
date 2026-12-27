package moderateapi_test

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
	"github.com/tamnd/learn3/moderate"
	"github.com/tamnd/learn3/moderate/moderateapi"
	"github.com/tamnd/learn3/ref"
)

// town has any number of people. Person 9 is the moderator, and each post belongs to the person with its number.
type town struct{}

func (town) Anybody(context.Context, []id.ID) (map[id.ID]access.Person, error) {
	return map[id.ID]access.Person{}, nil
}
func (town) Staff(context.Context) ([]id.ID, error) { return []id.ID{9}, nil }
func (town) Shut(*db.Tx, id.ID, string) error       { return nil }
func (town) NoPicture(*db.Tx, id.ID) error          { return nil }
func (town) Hide(*db.Tx, ref.Ref, bool) error       { return nil }
func (town) Remove(*db.Tx, ref.Ref) error           { return nil }
func (town) Copy(_ context.Context, r ref.Ref) (ref.Card, string, error) {
	author, _ := r.ID()
	return ref.Card{Ref: r, Title: "Buy now", Author: author}, "Buy now", nil
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := moderate.New(d, moderate.Options{People: town{}, Things: map[ref.Kind]moderate.Things{ref.Post: town{}}, Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			return map[ref.Ref]ref.Card{refs[0]: {Ref: refs[0]}}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		moderateapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int, parts ...string) string {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1"+path, strings.NewReader(body))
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
				t.Fatalf("%s as %d gives %d, want %d: %s", route, person, resp.StatusCode, status, b)
			}
			for _, p := range parts {
				if !strings.Contains(string(b), p) {
					t.Errorf("%s as %d has no %s: %s", route, person, p, b)
				}
			}
			return string(b)
		}

		post := ref.Of(ref.Post, 1)
		do(0, "POST /reports", `{"object":"`+post.String()+`","reason":"spam"}`, 401)
		do(2, "POST /reports", `{"object":"`+post.String()+`","reason":"boring"}`, 422)
		do(1, "POST /reports", `{"object":"`+post.String()+`","reason":"spam"}`, 403)
		do(2, "POST /reports", `{"object":"`+post.String()+`","reason":"spam","note":"pills"}`, 204)
		do(0, "GET /reports", "", 401)
		do(2, "GET /reports", "", 200, `"pills"`, `"done":false`)
		do(1, "GET /moderation/actions", "", 200, `"items":[]`)

		boss := access.Viewer{User: 9, Staff: true}
		cases, _, err := s.Queue(t.Context(), boss)
		if err != nil || len(cases) != 1 {
			t.Fatal(cases, err)
		}
		if err := s.Act(t.Context(), boss, cases[0].ID, moderate.Order{Kind: moderate.Warn, Reason: "No adverts."}); err != nil {
			t.Fatal(err)
		}
		told := do(1, "GET /moderation/actions", "", 200, `"warn"`, `"No adverts."`, `"open":true`)
		if strings.Contains(told, "moderator") {
			t.Errorf("the answer names the moderator: %s", told)
		}
		action := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(told)[1]
		do(2, "POST /moderation/actions/"+action+"/appeal", `{"text":"no"}`, 404)
		do(1, "POST /moderation/actions/"+action+"/appeal", `{"text":""}`, 422)
		do(1, "POST /moderation/actions/"+action+"/appeal", `{"text":"It is a joke."}`, 204)
		do(1, "POST /moderation/actions/"+action+"/appeal", `{"text":"It is a joke."}`, 409)
		do(0, "GET /moderation/totals", "", 200, `"spam":1`, `"warn":1`, `"appeals":1`)
	}, event.Migrations, db.Set{Feature: "moderate", FS: (*moderate.Service)(nil).Migrations()})
}

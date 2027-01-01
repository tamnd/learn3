package wantapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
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
	"github.com/tamnd/learn3/want"
	"github.com/tamnd/learn3/want/wantapi"
)

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := want.New(d, want.Options{Kinds: []ref.Kind{ref.Volume}, Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			return map[ref.Ref]ref.Card{refs[0]: {Ref: refs[0], URL: "/x"}}, nil
		}, People: people{}, Friends: func(_ context.Context, _, to id.ID) (bool, error) { return to != 3, nil }})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		wantapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) string {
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
				t.Fatalf("%s: the answer is %d %s, want %d", route, resp.StatusCode, b, status)
			}
			return string(b)
		}
		has := func(route string, words ...string) {
			t.Helper()
			got, from := do(1, route, "", 200), 0
			for _, x := range words {
				i := strings.Index(got[from:], x)
				if i < 0 {
					t.Fatalf("%s: %s does not have %q in this order", route, got, words)
				}
				from += i
			}
		}
		one := regexp.MustCompile(`"id":"([^"]+)"`)
		do(1, "POST /want", `{"object":"volume:math/L1"}`, 201)
		x := one.FindStringSubmatch(do(1, "POST /want", `{"title":"Knots","address":"https://example.org"}`, 201))[1]
		do(1, "POST /want", `{}`, 422)
		do(0, "POST /want", `{"title":"Knots"}`, 401)
		has("GET /want", "volume:math/L1", "Knots", "https://example.org")
		do(1, "PUT /want/"+x, `{"to":"first"}`, 204)
		has("GET /want", "Knots", "volume:math/L1")
		do(1, "PUT /want/"+x, `{"to":"last"}`, 204)
		has("GET /want", "volume:math/L1", "Knots")
		do(1, "PUT /want/"+x, `{"to":"up"}`, 422)
		do(2, "DELETE /want/"+x, "", 404)
		do(1, "DELETE /want/"+x, "", 204)
		do(1, "POST /learned", `{"object":"volume:math/L1"}`, 204)
		if got := do(1, "GET /want", "", 200); strings.Contains(got, "L1") {
			t.Errorf("the learned book is on the list: %s", got)
		}
		do(1, "POST /learned", `{"object":"volume:math/L1","again":true}`, 204)
		has("GET /learned", "volume:math/L1", `"again":true`)
		do(1, "DELETE /learned?object=volume:math/L1", "", 204)
		do(1, "DELETE /learned?object=volume:math/L1", "", 404)
		do(0, "GET /learned", "", 401)

		do(2, "POST /want/offers", `{"object":"volume:math/L2","to":"@Kim"}`, 204)
		do(2, "POST /want/offers", `{"object":"volume:math/L2","to":"minh"}`, 422)
		do(2, "POST /want/offers", `{"object":"volume:math/L2","to":"nobody"}`, 422)
		do(0, "POST /want/offers", `{"object":"volume:math/L2","to":"kim"}`, 401)
		has("GET /want/offers", "volume:math/L2", "lan")
		do(1, "DELETE /want/offers?object=volume:math/L2", "", 204)
		if got := do(1, "GET /want/offers", "", 200); strings.Contains(got, "L2") {
			t.Errorf("the answered offer is still there: %s", got)
		}
	}, event.Migrations, db.Set{Feature: "want", FS: (*want.Service)(nil).Migrations()})
}

// people has Kim, Lan and Minh with the ids 1 to 3.
type people struct{}

func (people) People(_ context.Context, ids []id.ID) (map[id.ID]access.Person, error) {
	out := map[id.ID]access.Person{}
	for _, x := range ids {
		out[x] = access.Person{ID: x, Handle: []string{"", "kim", "lan", "minh"}[x]}
	}
	return out, nil
}

func (people) Handles(_ context.Context, handles []string) (map[string]id.ID, error) {
	out := map[string]id.ID{}
	for _, h := range handles {
		if i := slices.Index([]string{"kim", "lan", "minh"}, h); i >= 0 {
			out[h] = id.ID(i + 1)
		}
	}
	return out, nil
}

func (people) Hidden(context.Context, id.ID) ([]id.ID, error) { return nil, nil }

func (people) Blocks(context.Context, id.ID, id.ID) (bool, error) { return false, nil }

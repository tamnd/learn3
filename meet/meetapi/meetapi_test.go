package meetapi_test

import (
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/meet"
	"github.com/tamnd/learn3/meet/meetapi"
	"github.com/tamnd/learn3/ref"
)

type item struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Starts  time.Time `json:"starts"`
	Zone    string    `json:"zone"`
	Version int       `json:"version"`
	Edit    bool      `json:"edit"`
	Items   []item    `json:"items"`
	Me      bool      `json:"me"`
	People  []item    `json:"people"`
}

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		ids, err := id.NewSource(1, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Everybody can read the channel, and the person 1 can change its meetings.
		const circle, space id.ID = 50, 51
		viewer := func(_ context.Context, p id.ID) (access.Viewer, error) {
			return access.Viewer{User: p, Spaces: []id.ID{circle}}, nil
		}
		s, err := meet.New(d, meet.Options{IDs: ids, Viewer: viewer, Channels: func(_ context.Context, v access.Viewer, x id.ID) (meet.Channel, error) {
			if x != space {
				return meet.Channel{}, nil
			}
			return meet.Channel{ID: x, Audience: access.In(circle), Rights: meet.Rights{Read: true, Edit: v.User == 1, Come: v.User != 0}}, nil
		}, Members: func(_ context.Context, _ access.Viewer, _ ref.Ref, people []id.ID) ([]access.Person, error) {
			return make([]access.Person, len(people)), nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return viewer(r.Context(), id.ID(n))
		}})
		meetapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int) (out item) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/meetings"+path, strings.NewReader(body))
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
		start := time.Now().Add(time.Hour).UTC().Truncate(time.Minute)
		draft := `{"channel":"` + space.String() + `","title":"Circle","starts":"` + start.Format(time.RFC3339) + `","zone":"Asia/Ho_Chi_Minh","weeks":3}`
		do(0, "POST ", draft, 401)
		do(2, "POST ", draft, 403)
		do(1, "POST ", strings.Replace(draft, space.String(), circle.String(), 1), 404)
		do(1, "POST ", strings.Replace(draft, "Circle", " ", 1), 422)
		list := do(1, "POST ", draft, 201).Items
		if len(list) != 3 || list[0].Zone != "Asia/Ho_Chi_Minh" || !list[1].Starts.Equal(start.AddDate(0, 0, 7)) || !list[0].Edit {
			t.Fatalf("got %+v", list)
		}
		do(0, "GET ", "", 401)
		for _, route := range []string{"GET ", "GET ?channel=" + space.String()} {
			if got := do(2, route, "", 200).Items; len(got) != 3 || got[0].ID != list[0].ID || got[0].Edit {
				t.Errorf("%s: got %+v", route, got)
			}
		}
		one := "/" + list[0].ID
		do(2, "PATCH "+one, `{"version":1,"title":"New"}`, 403)
		if got := do(1, "PATCH "+one, `{"version":1,"title":"New","starts":"`+start.Add(-2*time.Hour).Format(time.RFC3339)+`"}`, 200); got.Title != "New" || got.Version != 2 {
			t.Errorf("got %+v", got)
		}
		do(1, "PATCH "+one, `{"version":1,"title":"Newer"}`, 409)
		if got := do(2, "GET ?past=true&channel="+space.String(), "", 200).Items; len(got) != 1 || got[0].Title != "New" {
			t.Errorf("got %+v", got)
		}
		next := "/" + list[1].ID + "/people"
		do(0, "PUT "+next, `{"come":true}`, 401)
		if got := do(2, "PUT "+next, `{"come":true}`, 200); !got.Me || len(got.People) != 1 {
			t.Errorf("got %+v", got)
		}
		if got := do(1, "GET "+next, "", 200); got.Me || len(got.People) != 1 {
			t.Errorf("got %+v", got)
		}
		if got := do(2, "PUT "+next, `{"come":false}`, 200); got.Me || got.People == nil || len(got.People) != 0 {
			t.Errorf("got %+v", got)
		}
		do(1, "DELETE /"+list[1].ID+"?later=true", "", 204)
		do(1, "GET /"+list[2].ID, "", 404)
		do(1, "GET "+one, "", 200)
	}, event.Migrations, access.Migrations, db.Set{Feature: "meet", FS: (*meet.Service)(nil).Migrations()})
}

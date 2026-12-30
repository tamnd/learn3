package rhythmapi_test

import (
	"context"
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
	"github.com/tamnd/learn3/rhythm"
	"github.com/tamnd/learn3/rhythm/rhythmapi"
)

func TestAPI(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		now := time.Date(2027, 3, 3, 12, 0, 0, 0, time.UTC)
		s, err := rhythm.New(d, rhythm.Options{
			Now:    func() time.Time { return now },
			Viewer: func(_ context.Context, person id.ID) (access.Viewer, error) { return access.Viewer{User: person}, nil },
			Acts: func(context.Context, access.Viewer, time.Time, time.Time) ([]rhythm.Act, error) {
				return []rhythm.Act{{At: now}, {At: now.AddDate(0, 0, -1)}}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(r *http.Request) (access.Viewer, error) {
			n, _ := strconv.Atoi(r.Header.Get("X-Person"))
			return access.Viewer{User: id.ID(n)}, nil
		}})
		rhythmapi.New(s).Routes(m)
		srv := httptest.NewServer(m.Handler())
		defer srv.Close()

		do := func(person int, route, body string, status int, want string) {
			t.Helper()
			method, path, _ := strings.Cut(route, " ")
			r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+"/api/v1/rhythm"+path, strings.NewReader(body))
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
			if resp.StatusCode != status || want != "" && strings.TrimSpace(string(b)) != want {
				t.Errorf("%s: the answer is %d %s, want %d %s", route, resp.StatusCode, b, status, want)
			}
		}
		state := func(goal int, paused bool, pauses string) string {
			return `{"today":"2027-03-03","goal":` + strconv.Itoa(goal) + `,"done":2,"row":` + map[bool]string{true: "1", false: "0"}[goal == 2] + `,"weeks":1,"all":2,"since":"2027-03-02","days":["2027-03-02","2027-03-03"],"paused":` + strconv.FormatBool(paused) + `,"pauses":` + pauses + `}`
		}
		do(1, "GET ", "", 200, state(3, false, "[]"))
		do(1, "PUT ", `{"goal":2}`, 200, state(2, false, "[]"))
		do(1, "PUT ", `{"goal":1}`, 422, "")
		do(1, "POST /pauses", `{"from":"2027-03-04","weeks":2}`, 200, state(2, true, `[{"from":"2027-03-01","weeks":2}]`))
		do(1, "POST /pauses", `{"from":"soon","weeks":2}`, 422, "")
		do(1, "DELETE /pauses/2027-03-10", "", 200, state(2, false, "[]"))
		do(2, "GET ", "", 200, state(3, false, "[]"))
		do(0, "GET ", "", 401, "")
		do(0, "PUT ", `{"goal":2}`, 401, "")
	}, event.Migrations, db.Set{Feature: "rhythm", FS: (*rhythm.Service)(nil).Migrations()})
}

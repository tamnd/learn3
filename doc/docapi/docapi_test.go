package docapi_test

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/doc/docapi"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

func TestPreview(t *testing.T) {
	var user id.ID
	m := httpx.New(httpx.Options{Log: slog.New(slog.DiscardHandler), Authenticate: func(*http.Request) (access.Viewer, error) { return access.Viewer{User: user}, nil }})
	docapi.New(docapi.Options{
		Subject: "math",
		Word:    func(context.Context) func(string) string { return func(kind string) string { return "<" + kind + ">" } },
		Cards: func(_ context.Context, refs []ref.Ref) (map[ref.Ref]ref.Card, error) {
			cards := map[ref.Ref]ref.Card{}
			for _, r := range refs {
				cards[r] = ref.Card{Ref: r, Title: "Title of " + r.Key, URL: "/x"}
			}
			return cards, nil
		},
	}).Routes(m)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()

	send := func(body string, want int) (p docapi.Preview) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/preview", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: the status is %d, want %d", body, resp.StatusCode, want)
		}
		if want == http.StatusOK {
			if err := json.UnmarshalRead(resp.Body, &p); err != nil {
				t.Fatal(err)
			}
		}
		return p
	}

	send(`{"text": "a", "profile": "post"}`, http.StatusUnauthorized)
	user = 7
	send(`{"text": "a", "profile": "letter"}`, http.StatusUnprocessableEntity)
	if p := send(`{"text": "**b** <i> and @kim", "profile": "post"}`, http.StatusOK); !strings.Contains(p.HTML, "<strong>b</strong> &lt;i&gt;") || !strings.Contains(p.HTML, "Title of @kim") {
		t.Errorf("the preview is %s", p.HTML)
	}
}

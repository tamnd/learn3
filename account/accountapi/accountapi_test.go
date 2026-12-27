package accountapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3"
	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/account/accountapi"
	"github.com/tamnd/learn3/account/keytest"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/mail/mailtest"
	"github.com/tamnd/learn3/ref"
)

type site struct {
	t    *testing.T
	url  string
	s    *account.Service
	api  *accountapi.API
	box  *mailtest.Box
	last http.Header
}

func each(t *testing.T, fn func(s *site)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		box := new(mailtest.Box)
		s, err := account.New(d, account.Options{SignUp: account.Open, URL: "https://learn.example", Mail: box})
		if err != nil {
			t.Fatal(err)
		}
		var app *learn3.App
		api := accountapi.New(s, accountapi.Options{
			Cards:  func(ctx context.Context, r []ref.Ref) (map[ref.Ref]ref.Card, error) { return app.Cards(ctx, r) },
			Export: func(ctx context.Context, p id.ID, w io.Writer) error { return app.Export(ctx, p, w) },
		})
		log := slog.New(slog.DiscardHandler)
		app, err = learn3.New(learn3.Config{DB: d, Log: log, HTTP: httpx.Options{Authenticate: api.Authenticate}}, s, api)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(app.Handler())
		t.Cleanup(srv.Close)
		fn(&site{t: t, url: srv.URL, s: s, api: api, box: box})
	})
}

// do sends a request with a token and returns the answer.
func (s *site) do(token, route, body string, want int) string {
	s.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	r, err := http.NewRequestWithContext(s.t.Context(), method, s.url+path, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if resp.StatusCode != want {
		s.t.Fatalf("%s: the status is %d, want %d: %s", route, resp.StatusCode, want, b)
	}
	s.last = resp.Header
	return string(b)
}

func (s *site) signUp(handle string) string {
	s.t.Helper()
	return field(s.t, s.do("", "POST /api/v1/account/signup", `{"handle":"`+handle+`","password":"a long secret of nobody","year":1990}`, 201), "token")
}

func field(t *testing.T, body, name string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	s, _ := m[name].(string)
	return s
}

func has(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Fatalf("%q is not in %s", p, body)
		}
	}
}

func TestAccountRoutes(t *testing.T) {
	each(t, func(s *site) {
		kim, lan := s.signUp("kim"), s.signUp("lan")
		has(t, s.do(kim, "PATCH /api/v1/account", `{"bio":"I ask @lan about **groups**.","approves":true}`, 200), `<a class=\"ref user\" href=\"/@lan\"`, `"approves":true`)
		has(t, s.do(kim, "GET /api/v1/account/sessions", "", 200), `"device":"Firefox, Linux"`, `"here":true`)
		has(t, s.do("", "GET /api/v1/people/kim", "", 200), `"handle":"kim"`)
		has(t, s.do(lan, "PUT /api/v1/account/people/following/kim", "", 200), `"accepted":false`)
		has(t, s.do(kim, "GET /api/v1/account/people/waiting", "", 200), `"handle":"lan"`)
		s.do(kim, "PUT /api/v1/account/people/followers/lan", "", 204)
		has(t, s.do(kim, "GET /api/v1/account", "", 200), `"followers":1`)
		s.do(kim, "PUT /api/v1/account/people/blocked/lan", "", 204)
		s.do(lan, "GET /api/v1/people/kim", "", 404)
		// The end of a mute is not the end of a block.
		s.do(kim, "DELETE /api/v1/account/people/muted/lan", "", 204)
		has(t, s.do(kim, "GET /api/v1/account/people/blocked", "", 200), `"handle":"lan"`)
		s.do(kim, "DELETE /api/v1/account/people/blocked/lan", "", 204)
		s.do(lan, "GET /api/v1/people/kim", "", 200)
		s.do(kim, "PUT /api/v1/account/people/blocked/nobody", "", 404)
		s.do(kim, "GET /api/v1/account/people/enemies", "", 404)

		has(t, s.do(kim, "POST /api/v1/account/invites", `{"uses":1}`, 201), `"code"`)
		s.do(kim, "POST /api/v1/account/password", `{"old":"wrong","new":"another long secret"}`, 422)
		s.do(kim, "POST /api/v1/account/password", `{"old":"a long secret of nobody","new":"another long secret"}`, 204)
		s.do("", "POST /api/v1/account/signin", `{"handle":"kim","password":"a long secret of nobody"}`, 401)
		second := field(t, s.do("", "POST /api/v1/account/signin", `{"handle":"kim","password":"another long secret"}`, 201), "token")
		s.do(second, "POST /api/v1/account/signout", "", 204)
		s.do(second, "GET /api/v1/account", "", 401)
		has(t, s.do(kim, "POST /api/v1/account/leave", `{"password":"another long secret"}`, 200), `"until"`)
		s.do(kim, "GET /api/v1/account", "", 401)
		s.do("", "GET /api/v1/people/kim", "", 404)
	})
}

func TestPasskeyRoutes(t *testing.T) {
	each(t, func(s *site) {
		kim := s.signUp("kim")
		options := func(body string) []byte {
			var o struct {
				Options jsontext.Value `json:"options"`
			}
			if err := json.Unmarshal([]byte(body), &o); err != nil {
				t.Fatal(err)
			}
			return o.Options
		}
		phone := keytest.New(t, "https://learn.example")
		s.do(kim, "POST /api/v1/account/keys/options", `{"password":"wrong"}`, 422)
		made := phone.Make(options(s.do(kim, "POST /api/v1/account/keys/options", `{"password":"a long secret of nobody"}`, 200)))
		s.do("", "POST /api/v1/account/keys", `{"credential":`+string(made)+`}`, 401)
		key := s.do(kim, "POST /api/v1/account/keys", `{"name":"My phone","credential":`+string(made)+`}`, 201)
		has(t, key, `"name":"My phone"`)

		answer := phone.SignIn(options(s.do("", "POST /api/v1/account/signin/key/options", "", 200)))
		token := field(t, s.do("", "POST /api/v1/account/signin/key", `{"credential":`+string(answer)+`}`, 201), "token")
		has(t, s.do(token, "GET /api/v1/account", "", 200), `"handle":"kim"`)
		s.do("", "POST /api/v1/account/signin/key", `{"credential":`+string(answer)+`}`, 409)
		s.do("", "POST /api/v1/account/signin/key", `{}`, 401)
		has(t, s.do(token, "GET /api/v1/account/keys", "", 200), "My phone", `"seen"`)
		s.do(token, "DELETE /api/v1/account/keys/"+field(t, key, "id"), "", 204)
		has(t, s.do(token, "GET /api/v1/account/keys", "", 200), `"items":[]`)
	})
}

func TestMailRoutes(t *testing.T) {
	each(t, func(s *site) {
		kim := s.signUp("kim")
		code := func() string {
			t.Helper()
			_, code, _ := strings.Cut(s.box.Link(t, "kim@example.org"), account.LinkPath)
			return code
		}
		s.do(kim, "POST /api/v1/account/mail", `{"address":"kim","password":"a long secret of nobody"}`, 422)
		s.do(kim, "POST /api/v1/account/mail", `{"address":"kim@example.org","password":"wrong"}`, 422)
		s.do(kim, "POST /api/v1/account/mail", `{"address":"kim@example.org","password":"a long secret of nobody"}`, 204)
		has(t, s.do(kim, "GET /api/v1/account/mail", "", 200), `"address":""`)
		s.do("", "POST /api/v1/account/mail/confirm", `{"code":"`+code()+`"}`, 204)
		has(t, s.do(kim, "GET /api/v1/account/mail", "", 200), `"address":"kim@example.org"`)
		if body := s.do("", "GET /api/v1/people/kim", "", 200); strings.Contains(body, "example.org") {
			t.Fatalf("everybody can read the address in %s", body)
		}

		s.do("", "POST /api/v1/account/signin/mail", `{"address":"nobody@example.org"}`, 204)
		s.do("", "POST /api/v1/account/signin/mail", `{"address":"kim@example.org"}`, 204)
		link := code()
		s.do("", "POST /api/v1/account/signin/link", `{"code":"`+link+`","password":"short"}`, 422)
		token := field(t, s.do("", "POST /api/v1/account/signin/link", `{"code":"`+link+`"}`, 201), "token")
		has(t, s.do(token, "GET /api/v1/account", "", 200), `"handle":"kim"`)
		s.do("", "POST /api/v1/account/signin/link", `{"code":"`+link+`"}`, 409)
		s.do(kim, "POST /api/v1/account/mail/remove", `{"password":"a long secret of nobody"}`, 204)
		has(t, s.do(kim, "GET /api/v1/account/mail", "", 200), `"address":""`)
	})
}

func TestATokenHasOnlyItsScopes(t *testing.T) {
	each(t, func(s *site) {
		kim := s.signUp("kim")
		s.signUp("lan")
		body := s.do(kim, "POST /api/v1/account/tokens", `{"name":"backup","scopes":["people:read"],"days":30}`, 201)
		token := field(t, body, "token")
		s.do(token, "GET /api/v1/account", "", 200)
		s.do(token, "PUT /api/v1/account/people/following/lan", "", 403)
		// The routes for the account itself have no scope, so no token can use them.
		for _, route := range []string{"GET /api/v1/account/sessions", "GET /api/v1/account/tokens", "GET /api/v1/account/keys", "GET /api/v1/account/mail", "GET /api/v1/account/export"} {
			s.do(token, route, "", 403)
		}
		s.do(token, "POST /api/v1/account/tokens", `{"name":"more","scopes":["people:write"],"days":30}`, 403)
		s.do(kim, "DELETE /api/v1/account/tokens/"+field(t, body, "id"), "", 204)
		s.do(token, "GET /api/v1/account", "", 401)
	})
}

func TestExport(t *testing.T) {
	each(t, func(s *site) {
		b := []byte(s.do(s.signUp("kim"), "GET /api/v1/account/export", "", 200))
		if s.last.Get("Cache-Control") != "private, no-store" {
			t.Fatal("a cache can keep the export")
		}
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		if data, err := fs.ReadFile(z, "account/account.json"); err != nil || !bytes.Contains(data, []byte(`"kim"`)) {
			t.Fatal(string(data), err)
		}
	})
}

func TestCookie(t *testing.T) {
	each(t, func(s *site) {
		token := s.signUp("kim")
		w := httptest.NewRecorder()
		s.api.SignedIn(w, token)
		c := w.Result().Cookies()[0]
		if c.Name != "__Host-learn3" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
			t.Fatalf("the cookie is %v", c)
		}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.AddCookie(c)
		v, err := s.api.Authenticate(r)
		if err != nil || !v.SignedIn() {
			t.Fatal(v, err)
		}
		if err := s.s.SignOut(t.Context(), token); err != nil {
			t.Fatal(err)
		}
		// An old cookie makes a visitor, not an error page.
		if v, err = s.api.Authenticate(r); err != nil || v.SignedIn() {
			t.Fatal(v, err)
		}
	})
}

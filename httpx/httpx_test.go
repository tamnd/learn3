package httpx_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

type saveReq struct {
	ID       id.ID    `path:"id" json:"-"`
	Revision int      `header:"If-Match" json:"-"`
	Kinds    []string `query:"kind" json:"-"`
	Title    string   `json:"title"`
	About    ref.Ref  `json:"about,omitzero"`
}

type saved struct {
	ID       id.ID     `json:"id"`
	Revision int       `json:"revision"`
	Kinds    []string  `json:"kinds"`
	Title    string    `json:"title"`
	About    ref.Ref   `json:"about"`
	At       time.Time `json:"at"`
}

func save(_ context.Context, r saveReq) (saved, error) {
	if r.Title == "" {
		return saved{}, errs.Field("title", "the title is empty")
	}
	return saved{r.ID, r.Revision, r.Kinds, r.Title, r.About, time.UnixMilli(0).UTC()}, nil
}

type call struct {
	method, path, body string
	header             http.Header
	viewer             access.Viewer
	remote             string
}

func do(t *testing.T, m *httpx.Mux, c call) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(access.With(t.Context(), c.viewer), c.method, c.path, strings.NewReader(c.body))
	if c.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.header {
		r.Header[k] = v
	}
	if c.remote != "" {
		r.RemoteAddr = c.remote
	}
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, r)
	return w
}

func problem(t *testing.T, w *httptest.ResponseRecorder) (p httpx.Problem) {
	t.Helper()
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("the type is %q: %s", ct, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

var (
	quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
	ann   = access.Viewer{User: 1}
	x     = id.ID(77).String()
)

func newMux(opt httpx.Options) *httpx.Mux {
	if opt.Log == nil {
		opt.Log = quiet
	}
	return httpx.New(opt)
}

func TestJSON(t *testing.T) {
	m := newMux(httpx.Options{MaxBody: 200})
	m.JSON[saveReq, saved]("PATCH /api/v1/notes/{id}", save, httpx.Scope("notes:write"))
	w := do(t, m, call{method: "PATCH", path: "/api/v1/notes/" + x + "?kind=a,b&kind=c", body: `{"title":"Rank","about":"concept:math/rank"}`, viewer: ann, header: http.Header{"If-Match": {`"7"`}}})
	want := `{"id":"` + x + `","revision":7,"kinds":["a","b","c"],"title":"Rank","about":"concept:math/rank","at":"1970-01-01T00:00:00Z"}`
	if w.Code != 200 || w.Body.String() != want {
		t.Errorf("got %d %s\nwant %s", w.Code, w.Body, want)
	}
	for _, c := range []struct {
		name, path, body string
		status           int
		field            string
	}{
		{"an empty title", x, `{"title":""}`, 422, "title"},
		{"a wrong type", x, `{"title":5}`, 422, "title"},
		{"a wrong reference", x, `{"title":"a","about":"x"}`, 422, "about"},
		{"an unknown field", x, `{"title":"a","tile":"b"}`, 422, "tile"},
		{"the id in the body", x, `{"title":"a","ID":"0000000000001"}`, 422, "ID"},
		{"a double field", x, `{"title":"a","title":"b"}`, 422, ""},
		{"no JSON", x, `{"title"`, 422, ""},
		{"no body", x, ``, 422, ""},
		{"a large body", x, `{"title":"` + strings.Repeat("a", 300) + `"}`, 413, ""},
		{"a wrong id", "12", `{"title":"a"}`, 404, ""},
	} {
		w := do(t, m, call{method: "PATCH", path: "/api/v1/notes/" + c.path, body: c.body, viewer: ann})
		if p := problem(t, w); w.Code != c.status || p.Status != c.status || p.Field != c.field || p.Title == "" || p.Request == "" {
			t.Errorf("%s: %d %+v, want %d and the field %q", c.name, w.Code, p, c.status, c.field)
		}
	}
	w = do(t, m, call{method: "PATCH", path: "/api/v1/notes/" + x, body: `{"title":"a"}`, viewer: ann, header: http.Header{"Content-Type": {"text/plain"}}})
	if w.Code != 422 {
		t.Errorf("a body of plain text gives %d", w.Code)
	}
}

func TestWhoMay(t *testing.T) {
	m := newMux(httpx.Options{})
	ok := func(context.Context, httpx.None) (httpx.None, error) { return httpx.None{}, nil }
	m.JSON[httpx.None, httpx.None]("GET /read", ok, httpx.Scope("a:read"))
	m.JSON[httpx.None, httpx.None]("GET /mine", ok, httpx.Member())
	m.JSON[httpx.None, httpx.None]("POST /write", ok, httpx.Scope("a:write"))
	m.JSON[httpx.None, httpx.None]("POST /sign-in", ok, httpx.Open())
	token := access.Viewer{User: 1, Token: true, Scopes: []string{"a:read"}}
	for _, c := range []struct {
		name, method, path string
		v                  access.Viewer
		want               int
	}{
		{"a visitor reads", "GET", "/read", access.Viewer{}, 204},
		{"a visitor reads what needs an account", "GET", "/mine", access.Viewer{}, 401},
		{"a visitor writes", "POST", "/write", access.Viewer{}, 401},
		{"a visitor signs in", "POST", "/sign-in", access.Viewer{}, 204},
		{"a person writes", "POST", "/write", ann, 204},
		{"a token reads", "GET", "/read", token, 204},
		{"a token without the scope", "POST", "/write", token, 403},
		{"a token on a route with no scope", "GET", "/mine", token, 403},
	} {
		if w := do(t, m, call{method: c.method, path: c.path, viewer: c.v}); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
	w := do(t, m, call{method: "POST", path: "/write", viewer: ann, header: http.Header{"Sec-Fetch-Site": {"cross-site"}, "Accept": {"application/json"}}})
	if w.Code != 403 {
		t.Errorf("a form of another site gives %d", w.Code)
	}
}

func TestErrors(t *testing.T) {
	var log bytes.Buffer
	secret := errors.New("the password of the database")
	m := newMux(httpx.Options{Log: slog.New(slog.NewTextHandler(&log, nil)), ErrorPage: func(w http.ResponseWriter, _ *http.Request, p httpx.Problem) {
		w.WriteHeader(p.Status)
		_, _ = io.WriteString(w, "PAGE "+p.Title)
	}})
	m.JSON[httpx.None, httpx.None]("GET /api/v1/bad", func(context.Context, httpx.None) (httpx.None, error) { return httpx.None{}, secret })
	m.Page("GET /panic", func(http.ResponseWriter, *http.Request) error { panic(secret) })
	m.Page("GET /gone", func(http.ResponseWriter, *http.Request) error {
		return errs.Wrap(errs.NotFound, secret, "no such note")
	})
	m.Page("GET /half", func(w http.ResponseWriter, _ *http.Request) error { _, _ = io.WriteString(w, "half"); return secret })

	w := do(t, m, call{method: "GET", path: "/api/v1/bad?q=my+words"})
	if p := problem(t, w); w.Code != 500 || strings.Contains(p.Title, "password") || !strings.Contains(log.String(), "password") || !strings.Contains(log.String(), p.Request) {
		t.Errorf("an internal error gives %d %+v\nlog: %s", w.Code, p, &log)
	}
	if strings.Contains(log.String(), "words") {
		t.Error("the log has the query")
	}
	for _, c := range []struct {
		method, path, want string
		code               int
	}{
		{"GET", "/panic", "PAGE something went wrong on the server", 500}, // the exact text, so nothing of the stack is in it
		{"GET", "/gone", "PAGE no such note", 404},
		{"GET", "/half", "half", 200},
		{"GET", "/none", "PAGE this page does not exist", 404},
		{"POST", "/gone", "PAGE this address does not take POST", 405},
	} {
		if w := do(t, m, call{method: c.method, path: c.path, viewer: ann}); w.Code != c.code || w.Body.String() != c.want {
			t.Errorf("%s: %d %q", c.path, w.Code, w.Body)
		}
	}
	if !strings.Contains(log.String(), "http: panic") || !strings.Contains(log.String(), "httpx_test.go") {
		t.Errorf("the log has no stack of the panic: %s", &log)
	}
	if w := do(t, m, call{method: "GET", path: "/api/v1/none"}); w.Code != 404 || problem(t, w).Type != "https://learn3.tamnd.com/errors/not-found" {
		t.Errorf("a missing address of the API gives %d", w.Code)
	}
}

func TestLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newMux(httpx.Options{Limit: &httpx.Limiter{PerMinute: 60, Burst: 3}, Proxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}})
		m.JSON[httpx.None, httpx.None]("GET /x", func(context.Context, httpx.None) (httpx.None, error) { return httpx.None{}, nil })
		get := func(c call) int {
			c.method, c.path = "GET", "/x"
			w := do(t, m, c)
			if (w.Code == 429) != (w.Header().Get("Retry-After") == "1") {
				t.Errorf("%d with Retry-After %q", w.Code, w.Header().Get("Retry-After"))
			}
			return w.Code
		}
		a := call{remote: "[2001:db8::1]:99"}
		for range 3 {
			if get(a) != 204 {
				t.Fatal("the burst is too small")
			}
		}
		if get(a) != 429 || get(call{remote: "[2001:db8::2]:99"}) != 429 {
			t.Error("no limit for a network")
		}
		if get(call{remote: "[2001:db8::1]:99", viewer: ann}) != 204 || get(call{remote: "192.0.2.1:9"}) != 204 {
			t.Error("another person has to wait too")
		}
		// A client cannot take another address with a header, and a proxy can.
		if get(call{remote: "[2001:db8::1]:99", header: http.Header{"X-Forwarded-For": {"192.0.2.5"}}}) != 429 {
			t.Error("a client changes its address")
		}
		if get(call{remote: "10.0.0.1:99", header: http.Header{"X-Forwarded-For": {"192.0.2.5, 2001:db8::1, 10.0.0.2"}}}) != 429 {
			t.Error("the address behind the proxies is wrong")
		}
		time.Sleep(time.Second)
		if get(a) != 204 || get(a) != 429 {
			t.Error("a second does not give one request back")
		}
	})
}

type tree struct {
	Name string            `json:"name"`
	Kids []tree            `json:"kids,omitzero"`
	More map[string]*saved `json:"more"`
	Last *saved            `json:"last"`
}

func TestOpenAPI(t *testing.T) {
	m := newMux(httpx.Options{})
	m.JSON[saveReq, saved]("PATCH /api/v1/notes/{id}", save, httpx.Scope("notes:write"), httpx.Summary("Save a note"))
	m.JSON[httpx.None, httpx.List[tree]]("GET /api/v1/trees", func(context.Context, httpx.None) (l httpx.List[tree], err error) { return })
	m.Page("GET /page", func(http.ResponseWriter, *http.Request) error { return nil })
	b, err := m.OpenAPI("learn3", "1")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Paths      map[string]map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Paths) != 2 || d.Paths["/api/v1/notes/{id}"]["patch"]["summary"] != "Save a note" {
		t.Errorf("the paths are wrong: %s", b)
	}
	if n := len(d.Paths["/api/v1/notes/{id}"]["patch"]["parameters"].([]any)); n != 3 {
		t.Errorf("%d parameters, want 3", n)
	}
	if name := d.Paths["/api/v1/notes/{id}"]["patch"]["operationId"]; name != "patch_notes_id" {
		t.Errorf("the name of the operation is %v", name)
	}
	for _, name := range []string{"Problem", "httpx_test_saved", "httpx_test_tree", "List_httpx_test_tree"} {
		if d.Components.Schemas[name] == nil {
			t.Errorf("no schema for %s: %s", name, b)
		}
	}
	if last := fmt.Sprint(d.Components.Schemas["httpx_test_tree"]["properties"].(map[string]any)["last"]); !strings.Contains(last, "null") {
		t.Errorf("last can be null, and the document says %s", last)
	}
	// The caller can leave out each member of a request, so the document does not call one of them required.
	if d.Components.Schemas["httpx_test_saveReq"] != nil || strings.Contains(fmt.Sprint(d.Paths["/api/v1/notes/{id}"]["patch"]["requestBody"]), "required:[") {
		t.Errorf("the body of the request is wrong: %s", b)
	}
	if _, found := d.Components.Schemas["httpx_test_saved"]["required"]; !found {
		t.Errorf("the answer has no required member: %s", b)
	}
}

func TestWrongRoutes(t *testing.T) {
	type noName struct{ Title string }
	type open struct {
		ID id.ID `path:"id"`
	}
	type noPath struct {
		ID id.ID `path:"id" json:"-"`
	}
	type body struct {
		Title string `json:"title"`
	}
	for name, add := range map[string]func(*httpx.Mux){
		"no JSON name":      func(m *httpx.Mux) { m.JSON[noName, httpx.None]("POST /x", nil) },
		"no name in answer": func(m *httpx.Mux) { m.JSON[httpx.None, []noName]("GET /x", nil) },
		"a body can set it": func(m *httpx.Mux) { m.JSON[open, httpx.None]("GET /x/{id}", nil) },
		"not in the path":   func(m *httpx.Mux) { m.JSON[noPath, httpx.None]("GET /x", nil) },
		"GET with a body":   func(m *httpx.Mux) { m.JSON[body, httpx.None]("GET /x", nil) },
		"no method":         func(m *httpx.Mux) { m.JSON[body, httpx.None]("/x", nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			add(newMux(httpx.Options{}))
		}()
	}
}

type fileReq struct {
	Name string    `path:"name" json:"-"`
	Body io.Reader `body:"image/*" json:"-"`
}

// A route can take a file as it is, and a page can send one.
func TestFiles(t *testing.T) {
	m := newMux(httpx.Options{})
	m.JSON[fileReq, int]("POST /api/v1/files/{name}", func(_ context.Context, r fileReq) (int, error) {
		b, err := io.ReadAll(r.Body)
		return len(b), err
	}, httpx.Scope("files:write"), httpx.MaxBody(10), httpx.Summary("Send a file"))
	send := func(body string) *httptest.ResponseRecorder {
		return do(t, m, call{method: "POST", path: "/api/v1/files/a", body: body, viewer: ann, header: http.Header{"Content-Type": {"image/png"}}})
	}
	// No cache may give the answer for one person to another one, also when it is an error.
	const own = "private, no-store"
	if w := send("{}"); w.Code != 200 || w.Body.String() != "2" || w.Header().Get("Cache-Control") != own {
		t.Errorf("the answer is %d %s with %v", w.Code, w.Body, w.Header())
	}
	if w := send("more than ten"); w.Code != http.StatusRequestEntityTooLarge || w.Header().Get("Cache-Control") != own {
		t.Errorf("a large file has the status %d with %v", w.Code, w.Header())
	}

	m.Page("GET /files/{name}", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.File(w, r, strings.NewReader("<script>"), "image/png", "abc")
	})
	w := do(t, m, call{method: "GET", path: "/files/a"})
	if h := w.Header(); w.Code != 200 || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("the answer is %d with %v", w.Code, h)
	}
	if w = do(t, m, call{method: "GET", path: "/files/a", header: http.Header{"If-None-Match": {`"abc"`}}}); w.Code != http.StatusNotModified {
		t.Errorf("the same file has the status %d", w.Code)
	}
}

func TestForm(t *testing.T) {
	m := newMux(httpx.Options{MaxBody: 400})
	m.Page("POST /form", func(w http.ResponseWriter, r *http.Request) error {
		f, err := httpx.Form(r)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, f.Get("text"))
		return err
	})
	part := "--x\r\nContent-Disposition: form-data; name=\"text\"\r\n\r\nyes\r\n"
	for _, c := range []struct {
		kind, body string
		status     int
	}{
		{"application/x-www-form-urlencoded", "text=yes", 200},
		{"multipart/form-data; boundary=x", part + "--x--\r\n", 200},
		{"multipart/form-data; boundary=x", part, 422},
		{"multipart/form-data; boundary=x", part + strings.Repeat("a", 500), 413},
		{"application/x-www-form-urlencoded", "text=" + strings.Repeat("a", 500), 413},
		{"application/x-www-form-urlencoded", "text=%zz", 422},
	} {
		w := do(t, m, call{method: "POST", path: "/form", body: c.body, viewer: ann, header: http.Header{"Content-Type": {c.kind}}})
		if w.Code != c.status || c.status == 200 && w.Body.String() != "yes" {
			t.Errorf("%s %.30q: %d %s, want %d", c.kind, c.body, w.Code, w.Body, c.status)
		}
	}
}

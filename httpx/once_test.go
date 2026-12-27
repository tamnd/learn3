package httpx_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/id"
)

// kept has the answers in a map.
type kept map[string][]byte

func (k kept) Start(_ context.Context, person id.ID, name string, print []byte) ([]byte, bool, error) {
	key := person.String() + name
	b, ok := k[key]
	switch {
	case !ok:
		k[key], k[key+" print"] = nil, print
		return nil, false, nil
	case string(k[key+" print"]) != string(print):
		return nil, false, errs.New(errs.Invalid, "another request")
	}
	return b, true, nil
}

func (k kept) Finish(ctx context.Context, person id.ID, name string, answer []byte) error {
	k[person.String()+name] = answer
	return ctx.Err()
}

func (k kept) Forget(ctx context.Context, person id.ID, name string) error {
	delete(k, person.String()+name)
	return ctx.Err()
}

func TestOnce(t *testing.T) {
	type req struct {
		Title string `json:"title"`
	}
	n, fail, answers := 0, error(nil), kept{}
	made := func(_ context.Context, r req) (int, error) {
		if r.Title == "panic" {
			panic("no")
		}
		if fail != nil {
			return 0, fail
		}
		n++
		return n, nil
	}
	m := newMux(httpx.Options{Answers: answers, MaxBody: 100})
	m.JSON[req, int]("POST /once", made, httpx.Status(201), httpx.Once())
	m.JSON[req, int]("POST /always", made)
	post := func(user id.ID, path, key, title string) *httptest.ResponseRecorder {
		t.Helper()
		return do(t, m, call{method: "POST", path: path, body: `{"title":"` + title + `"}`, viewer: access.Viewer{User: user}, header: http.Header{"Idempotency-Key": {key}}})
	}
	check := func(name string, w *httptest.ResponseRecorder, code int, body string, again bool) {
		t.Helper()
		if w.Code != code || body != "" && w.Body.String() != body || (w.Header().Get("Idempotent-Replayed") == "true") != again {
			t.Errorf("%s: %d %s %v, want %d %s", name, w.Code, w.Body, w.Header(), code, body)
		}
	}
	check("the first", post(1, "/once", "a", "x"), 201, "1", false)
	check("the same", post(1, "/once", `"a"`, "x"), 201, "1", true)
	check("another content", post(1, "/once", "a", "y"), 422, "", false)
	check("another address", post(1, "/once?b", "a", "x"), 422, "", false)
	check("another person", post(2, "/once", "a", "x"), 201, "2", false)
	check("no key", post(1, "/once", "", "x"), 201, "3", false)
	check("no key again", post(1, "/once", "", "x"), 201, "4", false)
	check("a route without it", post(1, "/always", "b", "x"), 200, "5", false)
	check("a route without it again", post(1, "/always", "b", "x"), 200, "6", false)
	check("a long key", post(1, "/once", strings.Repeat("a", 201), "x"), 422, "", false)
	check("a large body", post(1, "/once", "large", strings.Repeat("x", 100)), 413, "", false)

	// After an error or a panic the same key can try again.
	fail = errors.New("broken")
	check("an error", post(1, "/once", "c", "x"), 500, "", false)
	fail = nil
	check("after the error", post(1, "/once", "c", "x"), 201, "7", false)
	check("a panic", post(1, "/once", "d", "panic"), 500, "", false)
	check("after the panic", post(1, "/once", "d", "x"), 201, "8", false)

	// The client leaves before the answer, and the next try gets it.
	ctx, leave := context.WithCancel(access.With(t.Context(), ann))
	r := httptest.NewRequestWithContext(ctx, "POST", "/leave", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "e")
	m.JSON[req, int]("POST /leave", func(context.Context, req) (int, error) { leave(); return 9, nil }, httpx.Once())
	m.Handler().ServeHTTP(httptest.NewRecorder(), r)
	if string(answers[ann.User.String()+"e"]) != "9" {
		t.Errorf("the answer is not kept: %q", answers[ann.User.String()+"e"])
	}

	b, err := m.OpenAPI("learn3", "1")
	if err != nil || strings.Count(string(b), "Idempotency-Key") != 2 {
		t.Errorf("the document has the header %d times, want 2, and the error %v", strings.Count(string(b), "Idempotency-Key"), err)
	}
}

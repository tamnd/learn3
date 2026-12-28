package client_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/errs"
)

type thing struct {
	Name string `json:"name"`
}

func TestDo(t *testing.T) {
	var fast atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, `{"name":%q}`, r.Header.Get("Authorization")+" "+r.Header.Get("Content-Type")+" "+string(b))
	})
	mux.HandleFunc("DELETE /thing", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /fast", func(w http.ResponseWriter, _ *http.Request) {
		if fast.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"title":"too fast"}`)
			return
		}
		fmt.Fprint(w, `{"name":"ok"}`)
	})
	mux.HandleFunc("GET /wrong", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		fmt.Fprint(w, `{"title":"this is too long","field":"title"}`)
	})
	mux.HandleFunc("GET /page", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, err := client.New(srv.URL+"/", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if c.Site() != srv.URL {
		t.Errorf("the site is %s", c.Site())
	}
	for _, x := range []struct {
		route string
		in    any
		want  string
		kind  errs.Kind
		err   string
	}{
		{"POST /echo", thing{"a"}, `Bearer secret application/json {"name":"a"}`, 0, ""},
		{"POST /echo", client.Bytes{Kind: "text/plain", Data: []byte("b")}, `Bearer secret text/plain b`, 0, ""},
		{"DELETE /thing", nil, "", 0, ""},
		{"GET /fast", nil, "ok", 0, ""},
		{"GET /wrong", nil, "", errs.Invalid, "title: this is too long"},
		{"GET /page", nil, "", errs.Internal, "not the one of learn3"},
		{"GET /nothing", nil, "", errs.Internal, "answers 404 Not Found"},
	} {
		out, err := c.Do[thing](t.Context(), x.route, x.in)
		if out.Name != x.want || (err == nil) != (x.err == "") || err != nil && (errs.KindOf(err) != x.kind || !strings.Contains(err.Error(), x.err)) {
			t.Errorf("%s: %+v, %v", x.route, out, err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Do[thing](ctx, "GET /fast", nil); err == nil {
		t.Error("a call that was stopped has no error")
	}
}

func TestNew(t *testing.T) {
	for _, site := range []string{"", "learn.example", "ftp://learn.example", "https://kim@learn.example", "https://learn.example/notes", "https://"} {
		if _, err := client.New(site, ""); err == nil {
			t.Errorf("%q is a site", site)
		}
	}
}

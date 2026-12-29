// Package httpx has typed JSON handlers, pages with errors, limits and an OpenAPI document that comes from the routes.
//
//	mux.JSON[CreateReq, Note]("POST /api/v1/notes", h.create, httpx.Scope("notes:write"), httpx.Status(201))
//
// The defaults are strict. A route that changes something needs an account, and an API token can use only the routes that name a scope.
package httpx

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
)

// Options has the settings of a Mux. The zero value works.
type Options struct {
	Log *slog.Logger

	// Authenticate returns the viewer of a request. When it is nil, the viewer comes from the context of the request, so a program with its own login calls access.With before this handler.
	Authenticate func(*http.Request) (access.Viewer, error)

	// ErrorPage shows an error to a person. When it is nil, the answer is plain text.
	ErrorPage func(http.ResponseWriter, *http.Request, Problem)

	// Proxies has the networks of proxies in front of the server. Only these can name the address of a client in X-Forwarded-For.
	Proxies []netip.Prefix

	// Limit is the speed for each person, or for each address without an account. When it is nil, there is no limit.
	Limit *Limiter

	// Answers keeps the answers of routes with Once. When it is nil, these routes do not look at the Idempotency-Key.
	Answers Answers

	// MaxBody is the largest body of a request in bytes, 1 MB when zero. A route can have its own limit.
	MaxBody int64

	// Share prepares the context of a GET request, so that all services read in one transaction. It is db.DB.Share. The Mux calls done when the answer begins, so a slow client or an open stream does not keep a connection to the database.
	Share func(ctx context.Context) (shared context.Context, done func())

	// ErrorURL is the start of the type of a problem, as "https://learn3.example.org/errors/".
	ErrorURL string
}

// Mux keeps the routes of an app.
type Mux struct {
	opt    Options
	mux    *http.ServeMux
	routes []*route
}

// New returns a Mux with no routes.
func New(opt Options) *Mux {
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.MaxBody == 0 {
		opt.MaxBody = 1 << 20
	}
	if opt.ErrorURL == "" {
		opt.ErrorURL = "https://learn3.tamnd.com/errors/"
	}
	return &Mux{opt: opt, mux: http.NewServeMux()}
}

type route struct {
	method, path string
	summary      string
	scope        string
	open         bool // no account is needed to change something
	member       bool // an account is needed to read
	status       int
	maxBody      int64
	cost         int
	json         bool
	once         bool // the same Idempotency-Key gives the first answer again
	req, resp    reflect.Type
	bind         *binder
}

// Option changes one route.
type Option func(*route)

// Scope names the scope that an API token needs. Without it, no token can use the route.
func Scope(s string) Option { return func(r *route) { r.scope = s } }

// Summary says what the route does, for the OpenAPI document.
func Summary(s string) Option { return func(r *route) { r.summary = s } }

// Scopes returns the scopes of all routes, which are the ones that an API token can have.
func (m *Mux) Scopes() []string {
	var list []string
	for _, r := range m.routes {
		if r.scope != "" && !slices.Contains(list, r.scope) {
			list = append(list, r.scope)
		}
	}
	slices.Sort(list)
	return list
}

// Patterns returns the patterns of all routes, as "GET /notes/{id}", in the order in which they came.
func (m *Mux) Patterns() []string {
	list := make([]string, len(m.routes))
	for i, r := range m.routes {
		list[i] = r.method + " " + r.path
	}
	return list
}

// Status sets the status of a good answer.
func Status(code int) Option { return func(r *route) { r.status = code } }

// MaxBody sets the largest body in bytes.
func MaxBody(n int64) Option { return func(r *route) { r.maxBody = n } }

// Cost sets how much of the speed limit one request uses. The default is 1.
func Cost(n int) Option { return func(r *route) { r.cost = n } }

// Open lets a visitor with no account use a route that changes something, as the sign-in itself.
func Open() Option { return func(r *route) { r.open = true } }

// Member makes a route that only reads need an account.
func Member() Option { return func(r *route) { r.member = true } }

// None is the request or the answer of a route that has none. An answer of None has the status 204.
type None struct{}

// List is one part of a long list. Next is the value of the parameter "before" for the next part, and is empty at the end.
type List[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitzero"`
}

func (m *Mux) add(pattern string, opts []Option) *route {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		panic(fmt.Sprintf("httpx: the pattern %q has no method", pattern))
	}
	r := &route{method: method, path: path, cost: 1, maxBody: m.opt.MaxBody}
	for _, o := range opts {
		o(r)
	}
	m.routes = append(m.routes, r)
	return r
}

// JSON adds a route. Req is filled from the path, the query, the headers and the body, as the tags of its fields say. See the package documentation of the tags at Bind.
func (m *Mux) JSON[Req, Resp any](pattern string, h func(context.Context, Req) (Resp, error), opts ...Option) {
	r := m.add(pattern, opts)
	r.json, r.req, r.resp = true, reflect.TypeFor[Req](), reflect.TypeFor[Resp]()
	b, err := newBinder(r.method, r.path, r.req)
	if err == nil {
		err = checkNames(r.resp)
	}
	if err != nil {
		panic(fmt.Sprintf("httpx: %s: %v", pattern, err))
	}
	r.bind = b
	if r.status == 0 {
		r.status = http.StatusOK
		if r.resp == reflect.TypeFor[None]() {
			r.status = http.StatusNoContent
		}
	}
	work := func(hr *http.Request) ([]byte, error) {
		var req Req
		if err := b.bind(hr, reflect.ValueOf(&req).Elem()); err != nil {
			return nil, err
		}
		resp, err := h(hr.Context(), req)
		if err != nil || r.status == http.StatusNoContent {
			return []byte{}, err
		}
		// Make the whole answer first, so that an error in it can still become an error answer.
		return json.Marshal(resp)
	}
	m.handle(pattern, r, func(w http.ResponseWriter, hr *http.Request) error {
		answer, err := m.once(w, hr, work)
		if err != nil {
			return err
		}
		if r.status == http.StatusNoContent {
			w.WriteHeader(r.status)
			return nil
		}
		send(w, r.status, "application/json", answer)
		return nil
	})
}

// Page adds a page. When h returns an error, the person sees the error page, and h must not have written anything before.
func (m *Mux) Page(pattern string, h func(http.ResponseWriter, *http.Request) error, opts ...Option) {
	m.handle(pattern, m.add(pattern, opts), h)
}

// Handle adds a standard handler, as one for files.
func (m *Mux) Handle(pattern string, h http.Handler, opts ...Option) {
	m.handle(pattern, m.add(pattern, opts), func(w http.ResponseWriter, r *http.Request) error { h.ServeHTTP(w, r); return nil })
}

func (m *Mux) handle(pattern string, rt *route, h func(http.ResponseWriter, *http.Request) error) {
	m.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		info(r.Context()).route = rt
		if err := m.guard(w, r, rt, h); err != nil {
			m.fail(w, r, err)
		}
	})
}

func (m *Mux) guard(w http.ResponseWriter, r *http.Request, rt *route, h func(http.ResponseWriter, *http.Request) error) error {
	r.Body = http.MaxBytesReader(w, r.Body, rt.maxBody)
	ctx := r.Context()
	if m.opt.Authenticate != nil {
		v, err := m.opt.Authenticate(r)
		if err != nil {
			return err
		}
		ctx = access.With(ctx, v)
		r = r.WithContext(ctx)
	}
	v := access.From(ctx)
	info(ctx).viewer = v
	if m.opt.Limit != nil && rt.cost > 0 {
		key := "a" + addressKey(info(ctx).client)
		if v.SignedIn() {
			key = "u" + v.User.String()
		}
		if wait := m.opt.Limit.Take(key, rt.cost); wait > 0 {
			return errs.Later(wait, "too many requests, wait a moment")
		}
	}
	safe := rt.method == http.MethodGet || rt.method == http.MethodHead
	if !v.SignedIn() && (rt.member || !safe && !rt.open) {
		return errs.New(errs.SignIn, "sign in first")
	}
	if v.Token && (rt.scope == "" || !v.Allows(rt.scope)) {
		if rt.scope == "" {
			return errs.New(errs.Denied, "a token cannot do this")
		}
		return errs.New(errs.Denied, "the token needs the scope %s", rt.scope)
	}
	return h(w, r)
}

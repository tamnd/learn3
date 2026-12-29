package httpx

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
)

type infoKey struct{}

type requestInfo struct {
	id     string
	client netip.Addr
	route  *route
	viewer access.Viewer
}

func info(ctx context.Context) *requestInfo {
	if i, ok := ctx.Value(infoKey{}).(*requestInfo); ok {
		return i
	}
	return &requestInfo{}
}

// RequestID returns the name of the request in the log. An error page shows it.
func RequestID(ctx context.Context) string { return info(ctx).id }

// Client returns the address of the client.
func Client(ctx context.Context) netip.Addr { return info(ctx).client }

var errPanic = errors.New("a handler panicked, and the log has the stack")

// Handler returns the handler for all routes.
func (m *Mux) Handler() http.Handler {
	cross := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		start := time.Now()
		in := &requestInfo{id: strings.ToLower(rand.Text()[:13]), client: m.client(r)}
		ctx, w := context.WithValue(r.Context(), infoKey{}, in), &writer{ResponseWriter: rw, begins: func() {}}
		if m.opt.Share != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			ctx, w.begins = m.opt.Share(ctx)
			defer w.begins()
		}
		r = r.WithContext(ctx)
		w.Header().Set("X-Request-Id", in.id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store") // most answers are for one person, and a route for everybody says so itself
		defer func() {
			if p := recover(); p != nil {
				if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(p)
				}
				// The stack goes to the log and to nothing else. An error page never gets it.
				m.opt.Log.ErrorContext(r.Context(), "http: panic", "request", in.id, "err", fmt.Sprint(p), "stack", string(debug.Stack()))
				m.fail(w, r, errPanic)
			}
			m.log(r, w, in, time.Since(start))
		}()
		if err := cross.Check(r); err != nil {
			m.fail(w, r, errs.Wrap(errs.Denied, err, "this request came from another site"))
			return
		}
		if _, pattern := m.mux.Handler(r); pattern == "" {
			m.missing(w, r)
			return
		}
		m.mux.ServeHTTP(w, r)
	})
}

// missing answers a request that has no route: a redirect to the clean path, a wrong method, or nothing.
func (m *Mux) missing(w http.ResponseWriter, r *http.Request) {
	rec := &recorder{header: http.Header{}}
	m.mux.ServeHTTP(rec, r)
	switch {
	case rec.code >= 300 && rec.code < 400:
		w.Header().Set("Location", rec.header.Get("Location"))
		w.WriteHeader(rec.code)
	case rec.code == http.StatusMethodNotAllowed:
		w.Header().Set("Allow", rec.header.Get("Allow"))
		m.show(w, r, Problem{Type: m.opt.ErrorURL + "method", Title: "this address does not take " + r.Method, Status: rec.code, Request: RequestID(r.Context())})
	default:
		m.fail(w, r, errs.New(errs.NotFound, "this page does not exist"))
	}
}

type recorder struct {
	header http.Header
	code   int
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(c int) {
	if r.code == 0 {
		r.code = c
	}
}
func (r *recorder) Write(b []byte) (int, error) { r.WriteHeader(http.StatusOK); return len(b), nil }

// log writes one line for each request. It has no query, because a query can have words of a person in it.
func (m *Mux) log(r *http.Request, w *writer, in *requestInfo, d time.Duration) {
	level, pattern := slog.LevelInfo, ""
	if in.route != nil {
		pattern = in.route.method + " " + in.route.path
	}
	if w.status() >= 500 {
		level = slog.LevelError
	}
	attrs := []slog.Attr{
		slog.String("request", in.id), slog.String("method", r.Method), slog.String("route", pattern),
		slog.Int("status", w.status()), slog.Int64("bytes", w.n), slog.Duration("time", d.Round(time.Microsecond)),
	}
	if in.viewer.SignedIn() {
		attrs = append(attrs, slog.String("user", in.viewer.User.String()))
	}
	m.opt.Log.LogAttrs(r.Context(), level, "http", attrs...)
}

type writer struct {
	http.ResponseWriter
	begins func() // called before each part of the answer
	code   int
	n      int64
}

func (w *writer) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}

func (w *writer) WriteHeader(c int) {
	w.begins()
	if w.code == 0 && c >= 200 {
		w.code = c
	}
	w.ResponseWriter.WriteHeader(c)
}

func (w *writer) Write(b []byte) (int, error) {
	w.begins()
	if w.code == 0 {
		w.code = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.n += int64(n)
	return n, err
}

// FlushError is for http.ResponseController.
func (w *writer) FlushError() error {
	w.begins()
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap is for the other methods of http.ResponseController.
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (m *Mux) client(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(host)
	addr = addr.Unmap()
	// Walk from the last proxy to the client, and stop at the first address that is not one of our proxies.
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && m.proxy(addr); i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = next.Unmap()
	}
	return addr
}

func (m *Mux) proxy(a netip.Addr) bool {
	for _, p := range m.opt.Proxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Problem is an error answer, as RFC 9457 describes it.
type Problem struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Status  int    `json:"status"`
	Field   string `json:"field,omitzero"`
	Request string `json:"request,omitzero"`

	Err error `json:"-"` // the error behind it, for an error page
}

var statuses = map[errs.Kind]int{
	errs.Internal: http.StatusInternalServerError,
	errs.Invalid:  http.StatusUnprocessableEntity,
	errs.SignIn:   http.StatusUnauthorized,
	errs.Denied:   http.StatusForbidden,
	errs.NotFound: http.StatusNotFound,
	errs.Conflict: http.StatusConflict,
	errs.TooMany:  http.StatusTooManyRequests,
	errs.TooLarge: http.StatusRequestEntityTooLarge,
	errs.Off:      http.StatusNotFound,
}

// StatusOf returns the HTTP status for an error.
func StatusOf(err error) int { return statuses[errs.KindOf(err)] }

// Wait sets the header Retry-After for an error that knows when the same action can work again.
func Wait(w http.ResponseWriter, err error) {
	if e, ok := errors.AsType[*errs.Error](err); ok && e.Wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((e.Wait+time.Second-1)/time.Second)))
	}
}

func (m *Mux) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil && errors.Is(err, context.Canceled) {
		return // the client left
	}
	kind := errs.KindOf(err)
	p := Problem{Type: m.opt.ErrorURL + kind.String(), Status: StatusOf(err), Request: RequestID(r.Context()), Err: err}
	if e, ok := errors.AsType[*errs.Error](err); ok && kind != errs.Internal {
		p.Title, p.Field = e.Msg, e.Field
	}
	if kind == errs.Internal {
		m.opt.Log.ErrorContext(r.Context(), "http: internal error", "request", p.Request, "err", err)
		p.Title = "something went wrong on the server"
	}
	if p.Title == "" {
		p.Title = kind.String()
	}
	Wait(w, err)
	if sw, ok := w.(*writer); ok && sw.code != 0 {
		return // the answer has started, so it is too late for an error page
	}
	m.show(w, r, p)
}

func (m *Mux) show(w http.ResponseWriter, r *http.Request, p Problem) {
	rt := info(r.Context()).route
	switch {
	case rt != nil && rt.json, strings.HasPrefix(r.URL.Path, "/api/"), strings.HasPrefix(r.Header.Get("Accept"), "application/json"):
		b, err := json.Marshal(p)
		if err != nil {
			m.opt.Log.WarnContext(r.Context(), "http: write an error", "err", err)
		}
		send(w, p.Status, "application/problem+json", b)
	case m.opt.ErrorPage != nil:
		m.opt.ErrorPage(w, m.known(r), p)
	default:
		http.Error(w, p.Title, p.Status)
	}
}

// known returns the request with its viewer, so that an error page is in the language of the person and has their menu. An address without a route has asked nobody yet.
func (m *Mux) known(r *http.Request) *http.Request {
	in := info(r.Context())
	if in.route == nil && m.opt.Authenticate != nil {
		if v, err := m.opt.Authenticate(r); err == nil {
			in.viewer = v
		}
	}
	if !in.viewer.SignedIn() {
		return r
	}
	return r.WithContext(access.With(r.Context(), in.viewer))
}

func send(w http.ResponseWriter, status int, kind string, b []byte) {
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(status)
	_, _ = w.Write(b) // an error here means that the client left
}

// Site returns the address of the site for a link that a person copies, as "https://learn.example.org". Known is the address that the host gave. When it is empty, the address has the name that the browser used, with HTTPS except on the own computer.
func Site(r *http.Request, known string) string {
	switch h := r.Host; {
	case known != "":
		return known
	case r.TLS == nil && (strings.HasPrefix(h, "localhost") || strings.HasPrefix(h, "127.0.0.1")):
		return "http://" + h
	default:
		return "https://" + h
	}
}

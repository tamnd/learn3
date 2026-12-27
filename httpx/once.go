package httpx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Answers keeps the first answers of requests with an Idempotency-Key. The package once has one for the database.
type Answers interface {
	// Start returns the first answer and true, or false when the work has to start now.
	Start(ctx context.Context, person id.ID, name string, print []byte) (answer []byte, done bool, err error)
	Finish(ctx context.Context, person id.ID, name string, answer []byte) error
	// Forget is for a request that did nothing.
	Forget(ctx context.Context, person id.ID, name string) error
}

const (
	onceHeader = "Idempotency-Key"
	onceMax    = 200 // characters of a key
)

// Once lets a program send the same request again with the same Idempotency-Key, and get the first answer again. Use it for a route that makes something. The answer is in the database for a day, so do not use it when the answer has a secret in it.
func Once() Option { return func(r *route) { r.once = true } }

// once does the work, or gets the first answer of the same request.
func (m *Mux) once(w http.ResponseWriter, r *http.Request, work func(*http.Request) ([]byte, error)) (b []byte, err error) {
	key := strings.Trim(r.Header.Get(onceHeader), `"`)
	v := access.From(r.Context())
	if key == "" || !info(r.Context()).route.once || m.opt.Answers == nil || !v.SignedIn() {
		return work(r)
	}
	if len(key) > onceMax {
		return nil, errs.New(errs.Invalid, "an Idempotency-Key has at most %d characters", onceMax)
	}
	body, err := io.ReadAll(Body(r))
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	print := sha256.New()
	_, _ = io.WriteString(print, r.Method+" "+r.URL.RequestURI()+"\n") // a hash returns no errors
	_, _ = print.Write(body)

	b, done, err := m.opt.Answers.Start(r.Context(), v.User, key, print.Sum(nil))
	if err != nil {
		return nil, err
	}
	if done {
		w.Header().Set("Idempotent-Replayed", "true")
		return b, nil
	}
	// The client can leave while the work ends. The next try needs the answer then, so this does not stop with the request.
	ctx := context.WithoutCancel(r.Context())
	worked := false
	defer func() {
		var err error
		if worked {
			err = m.opt.Answers.Finish(ctx, v.User, key, b)
		} else {
			err = m.opt.Answers.Forget(ctx, v.User, key)
		}
		if err != nil {
			m.opt.Log.ErrorContext(ctx, "http: keep an answer", "request", RequestID(ctx), "err", err)
		}
	}()
	b, err = work(r)
	worked = err == nil
	return b, err
}

// Package client calls the API of a learn3 site.
//
//	c, err := client.New("https://learn.example.org", os.Getenv("LEARN3_TOKEN"))
//	n, err := c.Do[note.Note](ctx, "GET /api/v1/notes/"+id, nil)
//
// An error of the site has the same kind and the same sentence as on the server, so errs.KindOf works here too.
package client

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tamnd/learn3/errs"
)

// Client calls one site for one person. Many goroutines can use it.
type Client struct {
	// HTTP does the requests. New gives it a time limit of 2 minutes for each one.
	HTTP *http.Client

	site, token string
}

// Bytes is a body that is not JSON.
type Bytes struct {
	Kind string // as "application/zip"
	Data []byte
}

const (
	maxAnswer = 64 << 20
	maxTries  = 20
	maxWait   = 2 * time.Minute
)

// New returns a client for the address of a site, as "https://learn.example.org". The token comes from the settings of the person.
func New(site, token string) (*Client, error) {
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return nil, fmt.Errorf("%q is not the address of a site, as https://learn.example.org", site)
	}
	return &Client{HTTP: &http.Client{Timeout: 2 * time.Minute}, site: u.Scheme + "://" + strings.ToLower(u.Host), token: token}, nil
}

// Site returns the address of the site without a slash at the end.
func (c *Client) Site() string { return c.site }

// Do calls a route, as "GET /api/v1/notes", and reads its answer. In is the body: nil, Bytes, or a value that becomes JSON.
//
// When the site says that this is too fast, Do waits as long as the site asks and tries again.
func (c *Client) Do[Out any](ctx context.Context, route string, in any) (out Out, err error) {
	method, path, _ := strings.Cut(route, " ")
	var body Bytes
	switch v := in.(type) {
	case nil:
	case Bytes:
		body = v
	default:
		body.Kind = "application/json"
		if body.Data, err = json.Marshal(in); err != nil {
			return out, err
		}
	}
	for try := 1; ; try++ {
		b, err := c.send(ctx, method, path, body)
		if e, ok := errors.AsType[*errs.Error](err); ok && e.Wait > 0 && e.Wait <= maxWait && try < maxTries {
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			case <-time.After(e.Wait):
				continue
			}
		}
		if err != nil || len(b) == 0 {
			return out, err
		}
		if err := json.Unmarshal(b, &out); err != nil {
			return out, fmt.Errorf("%s %s: the answer is not the one of learn3: %w", method, path, err)
		}
		return out, nil
	}
}

func (c *Client) send(ctx context.Context, method, path string, body Bytes) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, c.site+path, bytes.NewReader(body.Data))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/json")
	if body.Kind != "" {
		r.Header.Set("Content-Type", body.Kind)
	}
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	answer, err := c.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	b, err := io.ReadAll(io.LimitReader(answer.Body, maxAnswer+1))
	switch {
	case err != nil:
		return nil, err
	case len(b) > maxAnswer:
		return nil, fmt.Errorf("%s %s: the answer is too large", method, path)
	case answer.StatusCode >= 300:
		return nil, problem(answer, b)
	}
	return b, nil
}

// kinds is the way back from the status to the kind.
var kinds = map[int]errs.Kind{
	http.StatusUnprocessableEntity:   errs.Invalid,
	http.StatusBadRequest:            errs.Invalid,
	http.StatusUnauthorized:          errs.SignIn,
	http.StatusForbidden:             errs.Denied,
	http.StatusNotFound:              errs.NotFound,
	http.StatusConflict:              errs.Conflict,
	http.StatusTooManyRequests:       errs.TooMany,
	http.StatusRequestEntityTooLarge: errs.TooLarge,
}

func problem(answer *http.Response, body []byte) error {
	var p struct {
		Title string `json:"title"`
		Field string `json:"field"`
	}
	if json.Unmarshal(body, &p) != nil || p.Title == "" {
		// This is not from learn3, but from a proxy or from another program. So a 404 does not say that a thing is gone.
		return fmt.Errorf("%s answers %s", answer.Request.URL.Host, answer.Status)
	}
	e := &errs.Error{Kind: kinds[answer.StatusCode], Msg: p.Title, Field: p.Field}
	if e.Kind == errs.TooMany {
		n, _ := strconv.Atoi(answer.Header.Get("Retry-After"))
		e.Wait = time.Duration(max(n, 1)) * time.Second
	}
	return e
}

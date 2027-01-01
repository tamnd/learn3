package outside

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"
)

// Client asks other sites.
type Client struct {
	// HTTP makes the requests. The default is the client of New with a limit of 10 seconds.
	HTTP *http.Client

	// Agent tells the other site who asks, as "learn3 (+https://learn.example)".
	Agent string
}

// maxPage is how much of a page Client takes. The head of a page and the links in a profile come before this.
const maxPage = 2 << 20

var usual = New(10 * time.Second)

// Page returns the HTML at an address. A very long page is cut.
func (c *Client) Page(ctx context.Context, address string) (string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	r.Header.Set("Accept", "text/html")
	resp, err := c.do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || kind != "text/html" && kind != "application/xhtml+xml" {
		return "", fmt.Errorf("outside: the answer is %q with the status %d and not a page", kind, resp.StatusCode)
	}
	text, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	return string(text), err
}

func (c *Client) do(r *http.Request) (*http.Response, error) {
	if c.Agent != "" {
		r.Header.Set("User-Agent", c.Agent)
	}
	return cmp.Or(c.HTTP, usual).Do(r)
}

// Request is a question to the API of another site. It has one of Form, Value and Picture, and a request without all of these is a GET.
type Request struct {
	Address string
	Key     string // for the header Authorization, or empty
	Once    string // for the header Idempotency-Key, so that a second try does not do the work again, or empty

	Form    url.Values
	Value   any    // sent as JSON
	Picture []byte // a PNG
}

// Refusal is an answer with a status that is not 200.
type Refusal struct {
	Status int
	Host   string
}

func (r Refusal) Error() string {
	return fmt.Sprintf("outside: %s answers with the status %d", r.Host, r.Status)
}

// Key says that the other site does not take the key.
func (r Refusal) Key() bool {
	return r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden
}

// Final says that the same request can never work.
func (r Refusal) Final() bool {
	return r.Status >= 400 && r.Status < 500 && r.Status != http.StatusRequestTimeout && r.Status != http.StatusTooEarly && r.Status != http.StatusTooManyRequests
}

// maxAnswer is how much of an answer in JSON Client reads.
const maxAnswer = 256 << 10

// Ask sends a request and reads the answer in JSON. The answer can be nil. A status that is not 200 gives a Refusal.
func (c *Client) Ask(ctx context.Context, q Request, answer any) error {
	method, kind, body := http.MethodPost, "", q.Picture
	switch {
	case q.Form != nil:
		kind, body = "application/x-www-form-urlencoded", []byte(q.Form.Encode())
	case q.Value != nil:
		var err error
		if body, err = json.Marshal(q.Value); err != nil {
			return err
		}
		kind = "application/json"
	case q.Picture != nil:
		kind = "image/png"
	default:
		method = http.MethodGet
	}
	r, err := http.NewRequestWithContext(ctx, method, q.Address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Accept", "application/json")
	for name, value := range map[string]string{"Content-Type": kind, "Idempotency-Key": q.Once} {
		if value != "" {
			r.Header.Set(name, value)
		}
	}
	if q.Key != "" {
		r.Header.Set("Authorization", "Bearer "+q.Key)
	}
	resp, err := c.do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Refusal{resp.StatusCode, r.URL.Host}
	}
	if answer == nil {
		return nil
	}
	return json.UnmarshalRead(io.LimitReader(resp.Body, maxAnswer), answer)
}

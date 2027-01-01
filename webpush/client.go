package webpush

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/tamnd/learn3/outside"
)

// Sender sends a message.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Client sends a message to the push service and waits for the answer. An ended subscription gives ErrGone, and each other bad answer gives a *StatusError. No error has the address of the subscription in it.
type Client struct {
	// HTTP makes the requests. The address of a push service comes from a browser, and a person can write what they want there. So Send takes only the addresses of known push services, and the client of New does not connect to an address inside the network of the server, and it does not follow a redirect.
	HTTP *http.Client

	subject string
}

// New returns a client. The subject tells the push services who sends. It is an address with https: or mailto:, or empty.
func New(subject string) *Client {
	c := outside.New(30 * time.Second)
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{subject: subject, HTTP: c}
}

// Send sends one message.
func (c *Client) Send(ctx context.Context, m Message) error {
	to, key, auth, err := m.To.parse()
	if err != nil {
		return err
	}
	body, err := encrypt(m.Body, key, auth)
	if err != nil {
		return err
	}
	sign, err := m.Key.header(to, c.subject, time.Now())
	if err != nil {
		return err
	}
	address := m.To.Endpoint
	if !services.MatchString(address) {
		return ErrService
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("webpush: the endpoint is not an https address")
	}
	h := r.Header
	h.Set("Authorization", sign)
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Encoding", "aes128gcm")
	h.Set("TTL", strconv.Itoa(int(m.TTL.Seconds())))
	h.Set("Urgency", "normal")
	if m.Topic != "" {
		// A topic has at most 32 letters, and the push service must not learn what it says.
		sum := sha256.Sum256(slices.Concat(auth, []byte(m.Topic)))
		h.Set("Topic", b64.EncodeToString(sum[:24]))
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		// The error of the client has the whole address in it.
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return fmt.Errorf("webpush: no answer from %s: %w", to.Host, err)
	}
	defer func() {
		// A connection whose answer is read to the end can take the next message.
		_, _ = io.CopyN(io.Discard, resp.Body, 4096)
		_ = resp.Body.Close()
	}()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	}
	after, _ := strconv.Atoi(resp.Header.Get("Retry-After")) // a date there counts as nothing
	return &StatusError{resp.StatusCode, time.Duration(max(after, 0)) * time.Second}
}

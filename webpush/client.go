package webpush

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"syscall"
	"time"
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
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: control}
	return &Client{subject: subject, HTTP: &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConns:          20,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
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

// closed has the addresses that are not on the public internet, or that lead to one of these.
var closed = func() (list []netip.Prefix) {
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	} {
		list = append(list, netip.MustParsePrefix(p))
	}
	return list
}()

var open6 = netip.MustParsePrefix("2000::/3")

// public says whether an address is one of the public internet.
func public(a netip.Addr) bool {
	a = a.Unmap()
	if a.Zone() != "" || !a.IsGlobalUnicast() || a.IsPrivate() || a.Is6() && !open6.Contains(a) {
		return false
	}
	for _, p := range closed {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// control looks at the address after the name server answered, so a name that leads into the network of the server is of no use.
func control(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil || !public(a.Addr()) {
		return errors.New("this address is not on the public internet")
	}
	return nil
}

// Package outside makes requests to other sites whose addresses come from people.
//
// A person can write an address that leads into the network of the server, as the one of a database or of the cloud where the server runs. So the client connects only to addresses of the public internet. It looks at the address after the name server answered, because a name can lead to each address.
package outside

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Hops is how many redirects the client follows.
const Hops = 3

// ErrAddress says that the client does not connect to an address.
var ErrAddress = errors.New("this address is not on the public internet")

// New returns a client whose requests end after the limit. It takes only https, and it follows a redirect only to the same host. Any other redirect is the answer, so look at the status.
func New(limit time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: min(limit, 10*time.Second), ControlContext: control}
	return &http.Client{
		Timeout: limit,
		Transport: secure{&http.Transport{
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConns:          20,
		}},
		CheckRedirect: near,
	}
}

func near(r *http.Request, before []*http.Request) error {
	if len(before) > Hops || r.URL.Scheme != "https" || r.URL.Host != before[0].URL.Host {
		return http.ErrUseLastResponse
	}
	return nil
}

// secure refuses each address without https.
type secure struct{ next http.RoundTripper }

func (s secure) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errors.New("this address does not begin with https")
	}
	return s.next.RoundTrip(r)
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

// Public says whether an address is one of the public internet.
func Public(a netip.Addr) bool {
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
func control(_ context.Context, _, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil || !Public(a.Addr()) {
		return ErrAddress
	}
	return nil
}

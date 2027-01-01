package outside

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPublic(t *testing.T) {
	for _, a := range []string{"8.8.8.8", "142.250.74.10", "2a00:1450:4001:80e::200a", "2001:4860:4860::8888", "::ffff:8.8.8.8"} {
		if !Public(netip.MustParseAddr(a)) {
			t.Errorf("%s is refused", a)
		}
	}
	for _, a := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "0.0.0.0", "0.1.2.3", "224.0.0.1", "255.255.255.255", "240.0.0.1", "198.18.0.1",
		"::1", "::", "fe80::1", "fe80::1%eth0", "fd00::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a00:1", "2002:a00:1::", "2001:0:1::", "::7f00:1",
	} {
		if Public(netip.MustParseAddr(a)) {
			t.Errorf("%s is open", a)
		}
	}
}

func get(t *testing.T, c *http.Client, address string) (int, error) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(r)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, resp.Body.Close()
}

// TestClosed opens servers on this computer, and the client refuses each of them, also behind a name.
func TestClosed(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	c := New(time.Minute)
	for _, a := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if _, err := get(t, c, a); !errors.Is(err, ErrAddress) {
			t.Errorf("%s: %v", a, err)
		}
	}
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	if _, err := get(t, c, plain.URL); err == nil || !strings.Contains(err.Error(), "does not begin with https") {
		t.Errorf("an address without https gives %v", err)
	}
}

func TestRedirects(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := map[string]string{
			"/1": "/end", "/3": "/2", "/2": "/1", "/4": "/3", "/other": strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/end", "/plain": "http://" + r.Host + "/end",
		}[r.URL.Path]
		if to != "" {
			http.Redirect(w, r, to, http.StatusFound)
		}
	}))
	defer srv.Close()
	c := New(time.Minute)
	c.Transport = srv.Client().Transport // the one of New does not connect to this computer
	for path, want := range map[string]int{"/end": 200, "/1": 200, "/3": 200, "/4": 302, "/other": 302, "/plain": 302} {
		if status, err := get(t, c, srv.URL+path); err != nil || status != want {
			t.Errorf("%s gives %d and %v, want %d", path, status, err, want)
		}
	}
}

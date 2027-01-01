package outside

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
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

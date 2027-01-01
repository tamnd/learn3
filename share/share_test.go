package share_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/tamnd/learn3/share"
)

// Each link opens the network with the text and the address of the person, and nothing else can come into it.
func TestLinks(t *testing.T) {
	const text, address = "ker T = {0} & 100% + {url}\n#rank, hạng", "https://learn.example/math/L1?a=b&c=d#stmt"
	for _, n := range share.Networks() {
		link := share.Fill(n.Link, text, address)
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || strings.ContainsAny(link, " \n{}") {
			t.Errorf("%s: %q, %v", n.Name, link, err)
			continue
		}
		q := u.Query()
		if u.Fragment != "" {
			q, err = url.ParseQuery(u.EscapedFragment())
		}
		var all strings.Builder
		for _, v := range q {
			all.WriteString(strings.Join(v, "\n") + "\n")
		}
		if err != nil || !strings.Contains(all.String(), address) || strings.Contains(all.String(), text) != n.Text() {
			t.Errorf("%s: %q has %q", n.Name, link, all.String())
		}
		if got := share.Fill(n.Link, " ", address); strings.Contains(got, "%0A") || !strings.Contains(got, "learn.example") {
			t.Errorf("%s without a text: %q", n.Name, got)
		}
	}
}

func TestChoose(t *testing.T) {
	list, err := share.Choose("reddit", "x")
	if err != nil || len(list) != 2 || list[0].Title != "Reddit" || list[1].Title != "X" {
		t.Errorf("%v, %v", list, err)
	}
	for _, names := range [][]string{{"x", "x"}, {"X"}, {""}} {
		if _, err := share.Choose(names...); err == nil {
			t.Errorf("%q gives no error", names)
		}
	}
}

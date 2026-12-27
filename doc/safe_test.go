package doc_test

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

var allowed = map[string][]string{
	"p": {"class"}, "br": nil, "hr": nil, "em": nil, "strong": nil, "del": nil, "blockquote": nil, "ul": nil, "ol": {"start"}, "li": nil,
	"h2": {"id"}, "h3": {"id"}, "h4": {"id"}, "h5": {"id"}, "h6": {"id"}, "pre": nil, "code": {"class", "title"}, "span": {"class"},
	"a": {"class", "href", "title", "rel"}, "img": {"src", "alt", "loading"}, "div": {"class"}, "table": nil, "thead": nil, "tbody": nil,
	"tr": nil, "th": {"class"}, "td": {"class"}, "details": {"class", "open"}, "summary": nil,
}

// onlyOurs reads the HTML as a browser does, and checks that it has only elements and attributes that doc writes, each one closed in order.
func onlyOurs(s string) error {
	z := html.NewTokenizer(strings.NewReader(s))
	var open []string
	for {
		switch z.Next() {
		case html.ErrorToken:
			if errors.Is(z.Err(), io.EOF) && len(open) == 0 {
				return nil
			}
			return fmt.Errorf("%w with %v open", z.Err(), open)
		case html.CommentToken, html.DoctypeToken:
			return fmt.Errorf("a comment %q", z.Raw())
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			names, ok := allowed[t.Data]
			if !ok {
				return fmt.Errorf("the element %q", t.Data)
			}
			for _, a := range t.Attr {
				if !slices.Contains(names, a.Key) {
					return fmt.Errorf("the attribute %q of %q", a.Key, t.Data)
				}
				if a.Key == "href" && !strings.HasPrefix(a.Val, "/") && !strings.HasPrefix(a.Val, "#") && !slices.Contains([]string{"http", "https", "mailto"}, strings.ToLower(strings.SplitN(a.Val, ":", 2)[0])) {
					return fmt.Errorf("the link %q", a.Val)
				}
			}
			if t.Data != "br" && t.Data != "hr" && t.Data != "img" {
				open = append(open, t.Data)
			}
		case html.EndTagToken:
			t := z.Token()
			if len(open) == 0 || open[len(open)-1] != t.Data {
				return fmt.Errorf("the end of %q with %v open", t.Data, open)
			}
			open = open[:len(open)-1]
		}
	}
}

package library

import (
	"html"
	"regexp"
	"strings"
)

var (
	mathSource = regexp.MustCompile(`<annotation[^>]*>[^<]*</annotation>`)
	anyTag     = regexp.MustCompile(`<[^>]*>`)
)

// Title makes HTML from a title of a pack, which has its formulas between dollar signs.
func (s *Service) Title(text string) string {
	if !strings.Contains(text, "$") {
		return html.EscapeString(text)
	}
	var b strings.Builder
	parts := strings.Split(text, "$")
	for i, part := range parts {
		switch {
		case i%2 == 0:
			b.WriteString(html.EscapeString(part))
		case i == len(parts)-1:
			b.WriteString(html.EscapeString("$" + part)) // a dollar sign alone
		default:
			b.WriteString(formula(s.opt.Math, part, false))
		}
	}
	return b.String()
}

// Plain makes a text without formulas from a title, as "The equation ax+by=c". It is for a place that cannot have HTML, as the name of a window.
func (s *Service) Plain(text string) string {
	if !strings.Contains(text, "$") {
		return text
	}
	return plain(s.Title(text))
}

// plain makes a text from HTML. A formula loses its TeX and keeps its letters.
func plain(text string) string {
	return html.UnescapeString(anyTag.ReplaceAllString(mathSource.ReplaceAllString(text, ""), ""))
}

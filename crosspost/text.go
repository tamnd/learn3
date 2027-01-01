package crosspost

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	hostForm = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z](?:[a-z0-9-]*[a-z0-9])$`)
	nameForm = regexp.MustCompile(`^[\w.-]{1,200}$`)
)

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// short cuts a text at the end of a word, so that it has at most n characters.
func short(text string, n int) string {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	list := []rune(text)[:n-1]
	for i := len(list) - 1; i > n/2; i-- {
		if unicode.IsSpace(list[i]) {
			list = list[:i]
			break
		}
	}
	return strings.TrimRightFunc(string(list), unicode.IsSpace) + "…"
}

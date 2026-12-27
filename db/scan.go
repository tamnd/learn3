package db

import "strings"

// Replace walks over a query and calls param for each "?" and token for each {{token}}, and keeps the rest. It skips quoted text and comments. It is for the authors of dialects.
func Replace(query string, param func() string, token func(name string) string) string {
	var b strings.Builder
	b.Grow(len(query) + 16)
	for i := 0; i < len(query); {
		rest := query[i:]
		switch {
		case rest[0] == '\'' || rest[0] == '"':
			n := strings.IndexByte(rest[1:], rest[0])
			if n < 0 {
				b.WriteString(rest)
				return b.String()
			}
			b.WriteString(rest[:n+2])
			i += n + 2
		case strings.HasPrefix(rest, "--"):
			n := strings.IndexByte(rest, '\n')
			if n < 0 {
				return b.String()
			}
			i += n
		case strings.HasPrefix(rest, "{{"):
			n := strings.Index(rest, "}}")
			if n < 0 {
				b.WriteString(rest)
				return b.String()
			}
			b.WriteString(token(strings.TrimSpace(rest[2:n])))
			i += n + 2
		case rest[0] == '?':
			b.WriteString(param())
			i++
		default:
			b.WriteByte(rest[0])
			i++
		}
	}
	return b.String()
}

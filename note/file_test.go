package note

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/ref"
)

func TestFileRoundTrip(t *testing.T) {
	at := time.Date(2027, 3, 1, 9, 0, 0, 123e6, time.UTC)
	for _, f := range []File{
		{Title: "Rank"},
		{Title: "Rank", Text: "one line"},
		{Title: "Rank", Text: "\n\n  two empty lines before, and two after\n\n"},
		{Title: "Rank", Text: "---\ntitle: no\n---\n"},
		{Title: `A "title": with \ and 'all' # of it`, Text: "x"},
		{Title: "- [x] {y}", Text: "x", Aliases: []string{"a, b", "c]", `"d"`, "'e", "#f"}},
		{Title: "Hạng của ma trận", ID: 77, Created: at, Saved: at.Add(time.Hour), Deleted: at.Add(2 * time.Hour), Pinned: true, Text: "x"},
		{Title: "kernel", Kind: Margin, Place: &Place{Ref: ref.Ref{Kind: ref.Concept, Key: "math/kernel"}, Quote: "the  map $\\ker f$ is \"small\"\nhere", Before: "so ", After: " \\$5", Lang: "en"}},
		{Title: "kernel", Kind: Understood, Place: &Place{Ref: ref.Ref{Kind: ref.Section, Key: "math/L1/01-lines/01-equations"}}, Text: "It keeps sums."},
		{Title: "Rank", Front: "cssclasses:\n  - wide\n# a comment\nid: 202401011200\nlang: vi\nlink: https://example.com\n", Text: "x"},
	} {
		f.Path = "a/b.md"
		if got := ReadFile(f.Path, f.String()); !reflect.DeepEqual(got, f) {
			t.Errorf("the file\n%s\ncomes back as\n%+v, want\n%+v", f, got, f)
		}
	}
}

func TestReadFile(t *testing.T) {
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		text string
		want File
	}{
		"no top":         {"# Rank\n\ntext\n", File{Text: "# Rank\n\ntext"}},
		"windows":        {"\ufeff---\r\ntitle: Rank\r\n---\r\ntext\r\n", File{Title: "Rank", Text: "text"}},
		"empty":          {"", File{}},
		"empty top":      {"---\n---\ntext", File{Text: "text"}},
		"a line":         {"---\nThis is a text after a line.\n---\nmore", File{Text: "---\nThis is a text after a line.\n---\nmore"}},
		"no end":         {"---\ntitle: Rank\n\ntext", File{Text: "---\ntitle: Rank\n\ntext"}},
		"tags in a line": {"---\ntags: exam, Algebra #x\n---\nhas #exam", File{Tags: []string{"algebra"}, Text: "has #exam"}},
		"tags in a list": {"---\ntags:\n  - math/algebra\n- \"exam\"\nauthor: Lan\n---\ntext", File{Tags: []string{"math-algebra", "exam"}, Front: "author: Lan\n", Text: "text"}},
		"tags in []":     {"---\ntags: [a, 'b', \"c\"]\naliases: [Hạng, 'it''s, so']\n---\n", File{Tags: []string{"a", "b", "c"}, Aliases: []string{"Hạng", "it's, so"}}},
		"a strange tag":  {"---\ntags: [2024, a]\n---\n", File{Tags: []string{"a"}, Front: "tags: [2024, a]\n"}},
		"times":          {"---\ncreated: 2024-05-01\nsaved: not a time\n---\n", File{Created: day, Front: "saved: not a time\n"}},
		"their times":    {"---\ndate: 2024-05-01\nupdated: 2024-05-01 10:30\n---\n", File{Created: day, Saved: day.Add(10*time.Hour + 30*time.Minute), Front: "date: 2024-05-01\nupdated: 2024-05-01 10:30\n"}},
		"their about":    {"---\nabout: my cat\nquote: miau\nlang: en\n---\n", File{Front: "about: my cat\nquote: miau\nlang: en\n"}},
		"two titles":     {"---\ntitle: One\ntitle: Two\n---\n", File{Title: "One", Front: "title: Two\n"}},
		"a long title":   {"---\ntitle: >-\n  One\n  two\npinned: true\n---\n", File{Title: "One two", Pinned: true}},
		"broken":         {"---\ntags: [a, \"b\naliases: [\ntitle: \"\n---\nx", File{Tags: []string{"a", "b"}, Title: "\"", Text: "x"}},
	} {
		if got := ReadFile("", c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func FuzzReadFile(f *testing.F) {
	f.Add("---\ntitle: \"Rank\"\ntags: [a, b]\naliases:\n  - x\n---\n\ntext\n")
	f.Add("---\nabout: concept:math/rank\nquote: 'a'\ncreated: 2027-01-01\n---\n")
	f.Fuzz(func(t *testing.T, text string) {
		a := ReadFile("a.md", text)
		b := ReadFile("a.md", a.String())
		// The tags go into the text when the note is made, so they are not part of this.
		a.Tags, b.Tags = nil, nil
		if !strings.Contains(a.Front, "tags") && !reflect.DeepEqual(a, b) {
			t.Errorf("%q is %+v, and then %+v", text, a, b)
		}
	})
}

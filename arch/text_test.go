package arch

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var textFiles = []string{".md", ".go", ".html", ".css", ".js", ".toml", ".yml", ".yaml", ".sql"}

// words are not used in the text of learn3, because they praise and do not explain.
var words = regexp.MustCompile(`(?i)\b(seamless(ly)?|elegant(ly)?|powerful|robust|leverag(e|es|ing)|delve|blazing(ly)?|effortless(ly)?|cutting-edge|game-chang(er|ing)|crucial(ly)?|stunning)\b`)

var prose = regexp.MustCompile("^[A-Za-z*`\\[]")

// TestText checks the rules for text in CONTRIBUTING.md.
func TestText(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "testdata" || d.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains(textFiles, filepath.Ext(path)) || strings.HasSuffix(path, "text_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code, last := false, ""
		for i, line := range strings.Split(string(b), "\n") {
			if strings.ContainsAny(line, "\u2013\u2014") {
				t.Errorf("%s:%d: a long dash", path, i+1)
			}
			if w := words.FindString(line); w != "" {
				t.Errorf("%s:%d: the word %q", path, i+1, w)
			}
			if filepath.Ext(path) != ".md" {
				continue
			}
			if strings.HasPrefix(line, "```") {
				code, last = !code, ""
				continue
			}
			if !code && prose.MatchString(line) && prose.MatchString(last) {
				t.Errorf("%s:%d: a paragraph with a line break", path, i+1)
			}
			last = line
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

package arch

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// ownRule finds the rule that a style sheet has for a class alone, as ".card {".
var ownRule = regexp.MustCompile(`(?m)^\.[a-z-]+ \{`)

// TestStyleNames finds a class name that has two meanings. The style sheet of the shell is on each page, so a second rule for the same class changes things on pages that its author did not think of.
func TestStyleNames(t *testing.T) {
	const shell = "../ui/assets/learn3.css"
	rules := func(file string) []string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return ownRule.FindAllString(string(b), -1)
	}
	common := map[string]bool{}
	for _, r := range rules(shell) {
		if common[r] {
			t.Errorf("%s has two rules %s }", shell, r)
		}
		common[r] = true
	}
	files, err := filepath.Glob("../*/*/assets/*.css")
	if err != nil {
		t.Fatal(err)
	}
	if len(common) == 0 || len(files) == 0 {
		t.Fatal("there are no style sheets")
	}
	for _, file := range files {
		for _, r := range rules(file) {
			if common[r] {
				t.Errorf("%s has a rule %s }, and the style sheet of the shell has one too", file, r)
			}
		}
	}
}

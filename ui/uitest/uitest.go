// Package uitest has the checks for the words of a package with pages.
package uitest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

var inPage = regexp.MustCompile(`"([a-z][a-z0-9_]*)"`)

// Words reads the folder "words" of the package that runs the test. The first argument is the folder with the templates, and the others are the folders with Go code. The test fails when nothing uses a word, and when a language has no text for an error message in the code. A word that ends with _ in the code, as "month_", stands for all words that start so.
//
// ui.Web finds the words that are missing, so this check is not here.
func Words(t *testing.T, pages string, code ...string) {
	t.Helper()
	used, messages := map[string]bool{}, map[string]string{}
	err := filepath.WalkDir(pages, func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".html" {
			return err
		}
		b, err := os.ReadFile(path)
		for _, m := range inPage.FindAllSubmatch(b, -1) {
			used[string(m[1])] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range append([]string{"."}, code...) {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s has no Go files: %v", dir, err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				read(t, f, used, messages)
			}
		}
	}
	list, err := filepath.Glob("words/*.toml")
	if err != nil || len(list) == 0 {
		t.Fatalf("there are no words: %v", err)
	}
	for _, f := range list {
		var words map[string]any
		if _, err := toml.DecodeFile(f, &words); err != nil {
			t.Fatal(err)
		}
		for key := range words {
			if key != "errors" && !isUsed(used, key) {
				t.Errorf("%s: nothing uses the word %s", f, key)
			}
		}
		if filepath.Base(f) == "en.toml" {
			continue // the code has the messages in English
		}
		texts, _ := words["errors"].(map[string]any)
		for m, where := range messages {
			text, _ := texts[m].(string)
			if text == "" {
				t.Errorf("%s: the message %q of %s has no text", f, m, where)
			} else if a, b := verbs(m), verbs(text); !slices.Equal(a, b) {
				t.Errorf("%s: the message %q has the values %v, and its text has %v", f, m, a, b)
			}
		}
		for m := range texts {
			if messages[m] == "" {
				t.Errorf("%s: no code has the message %q", f, m)
			}
		}
	}
}

func isUsed(used map[string]bool, key string) bool {
	if used[key] {
		return true
	}
	for u := range used {
		if strings.HasSuffix(u, "_") && strings.HasPrefix(key, u) {
			return true
		}
	}
	return false
}

var verb = regexp.MustCompile(`%(\[\d+\])?[a-z]`)

func verbs(s string) []string { return verb.FindAllString(s, -1) }

// read finds the texts in a Go file, and the messages in calls of errs.New, errs.Field, errs.Later and errs.Wrap.
func read(t *testing.T, path string, used map[string]bool, messages map[string]string) {
	t.Helper()
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING {
				used[s] = true
			}
		case *ast.CallExpr:
			fn, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := fn.X.(*ast.Ident); !ok || x.Name != "errs" {
				return true
			}
			at, ok := map[string]int{"New": 1, "Field": 1, "Later": 1, "Wrap": 2}[fn.Sel.Name]
			if !ok || len(n.Args) <= at {
				return true
			}
			if len(n.Args) > 0 {
				// An internal error never shows its message.
				if k, ok := n.Args[0].(*ast.SelectorExpr); ok && k.Sel.Name == "Internal" {
					return true
				}
			}
			lit, ok := n.Args[at].(*ast.BasicLit)
			if !ok {
				t.Errorf("%s: the message is not a constant text, so nobody can translate it", set.Position(n.Pos()))
				return true
			}
			if s, err := strconv.Unquote(lit.Value); err == nil {
				messages[s] = set.Position(n.Pos()).String()
			}
		}
		return true
	})
}

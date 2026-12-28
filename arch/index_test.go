package arch

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// partIndex finds an index that has only the rows with a value in its first column, as "(series, part) WHERE series > 0".
var partIndex = regexp.MustCompile(`CREATE (?:UNIQUE )?INDEX \w+ ON \w+ \((\w+)[^)]*\) WHERE (\w+) (>|<>) (0|'')`)

// oneRow finds a query that names its row.
var oneRow = regexp.MustCompile(`\bid = \?`)

// TestPartIndexes finds a query that SQLite answers without such an index. SQLite uses the index only when the query has the condition of the index in the same words. With "series = ?" alone it reads the whole table, because it does not know the value of the parameter when it makes the plan.
func TestPartIndexes(t *testing.T) {
	files, err := filepath.Glob("../*/migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range partIndex.FindAllStringSubmatch(string(b), -1) {
			column, condition := m[1], m[2]+" "+m[3]+" "+m[4]
			if m[2] != column {
				continue // the first column alone finds the rows
			}
			found++
			for _, at := range without(t, filepath.Dir(filepath.Dir(file)), column, condition) {
				t.Errorf("%s: the query looks for %s and does not say %s, as the index in %s wants", at, column, condition, file)
			}
		}
	}
	if found == 0 {
		t.Fatal("there are no such indexes")
	}
}

// without returns the places in a package that compare a column with a parameter and leave the condition of the index out.
func without(t *testing.T, dir, column, condition string) (places []string) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	if dir == filepath.Join("..", "search") && column == "author" {
		return nil // the index of the words finds the rows, and the author only filters them
	}
	compares := regexp.MustCompile(`\b` + column + ` (= \?|\{\{in)`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		set := token.NewFileSet()
		tree, err := parser.ParseFile(set, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, _ := strconv.Unquote(lit.Value)
			if _, after, ok := strings.Cut(text, " SET "); ok {
				_, text, _ = strings.Cut(after, " WHERE ") // the part before gives new values
			}
			if oneRow.MatchString(text) {
				return true
			}
			if compares.MatchString(text) && !strings.Contains(text, condition) {
				places = append(places, set.Position(lit.Pos()).String())
			}
			return true
		})
	}
	return places
}

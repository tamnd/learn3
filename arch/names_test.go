package arch

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the list of names again")

// open reports whether other programs can use a package. Programs, examples and the helpers for tests are not part of the promise.
func open(path string) bool {
	top, _, _ := strings.Cut(path, "/")
	return top != "cmd" && top != "examples" && top != "arch" && !strings.HasSuffix(path, "test")
}

// TestNames compares the exported names of the packages with testdata/names.txt. A name in this file is a promise to other programs: after version 1.0 it stays, with its type.
func TestNames(t *testing.T) {
	var lines []string
	for _, p := range packages(t) {
		path := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		if open(path) {
			lines = append(lines, names(t, path)...)
		}
	}
	slices.Sort(lines)
	const file = "testdata/names.txt"
	if *update {
		if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	kept := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(text), "\r", "")), "\n")
	for _, l := range kept {
		if _, found := slices.BinarySearch(lines, l); !found {
			t.Errorf("gone or changed: %s", l)
		}
	}
	for _, l := range lines {
		if !slices.Contains(kept, l) {
			t.Errorf("new: %s", l)
		}
	}
	if t.Failed() {
		t.Log("a program can use each of these names. If the change is right, run: go test ./arch -run TestNames -update")
	}
}

// names gives one line for each exported name of a package, each exported field and each method.
func names(t *testing.T, path string) (lines []string) {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob(filepath.Join("..", filepath.FromSlash(path), "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(format string, args ...any) {
		lines = append(lines, cmp.Or(path, "learn3")+": "+fmt.Sprintf(format, args...))
	}
	show := func(n ast.Node) string {
		var b bytes.Buffer
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(b.String()), " ")
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				d.Body, d.Doc = nil, nil
				if d.Recv != nil && !ast.IsExported(strings.TrimLeft(show(d.Recv.List[0].Type), "*")) {
					continue
				}
				add("%s", show(d))
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if n.IsExported() {
								kind := ""
								if s.Type != nil {
									kind = " " + show(s.Type)
								}
								add("%s %s%s", d.Tok, n.Name, kind)
							}
						}
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							typeNames(s, show, add)
						}
					}
				}
			}
		}
	}
	return lines
}

func typeNames(s *ast.TypeSpec, show func(ast.Node) string, add func(string, ...any)) {
	head := s.Name.Name
	if s.TypeParams != nil {
		var list []string
		for _, f := range s.TypeParams.List {
			for _, n := range f.Names {
				list = append(list, n.Name+" "+show(f.Type))
			}
		}
		head += "[" + strings.Join(list, ", ") + "]"
	}
	if s.Assign.IsValid() {
		head += " ="
	}
	var fields *ast.FieldList
	switch k := s.Type.(type) {
	case *ast.StructType:
		add("type %s struct", head)
		fields = k.Fields
	case *ast.InterfaceType:
		add("type %s interface", head)
		fields = k.Methods
	default:
		add("type %s %s", head, show(k))
		return
	}
	for _, f := range fields.List {
		if len(f.Names) == 0 {
			add("type %s has %s", s.Name.Name, show(f.Type))
		}
		for _, n := range f.Names {
			if n.IsExported() {
				add("type %s.%s %s", s.Name.Name, n.Name, strings.TrimPrefix(show(f.Type), "func"))
			}
		}
	}
}

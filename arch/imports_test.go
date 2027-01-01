package arch

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/tamnd/learn3"

// kernel has the packages under every feature.
var kernel = []string{"id", "ref", "errs", "access", "db", "event", "job", "pace", "once", "live", "blob", "doc", "archive", "httpx", "day", "cover", "poster", "ui", "mail", "outside", "webpush"}

// features has one entry for each product.
var features = []string{"account", "post", "react", "list", "tag", "moderate", "library", "note", "blog", "path", "practice", "progress", "rhythm", "review", "want", "discuss", "search", "notify", "group", "chat", "direct", "shelf", "meet", "share", "room", "crosspost"}

// outside has the kernel packages and the standard packages that a service must not import, because they belong to HTTP and pages.
var outside = []string{module + "/httpx", module + "/ui", "net/http", "html/template"}

type pkg struct {
	ImportPath string
	Imports    []string
}

func packages(t *testing.T) []pkg {
	t.Helper()
	cmd := exec.Command("go", "list", "-json=ImportPath,Imports", "./...")
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var list []pkg
	dec := jsontext.NewDecoder(strings.NewReader(string(out)))
	for {
		var p pkg
		err := json.UnmarshalDecode(dec, &p)
		if errors.Is(err, io.EOF) {
			return list
		}
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, p)
	}
}

// allowed says whether the package "from" may import the package "to". Both are paths inside the module, and the root is "".
func allowed(from, to string) bool {
	top, sub, _ := strings.Cut(from, "/")
	toTop, _, _ := strings.Cut(to, "/")
	switch {
	case top == "cmd", top == "examples", top == "full":
		return true
	case slices.Contains(kernel, top), top == "":
		return slices.Contains(kernel, toTop)
	case top == "client":
		return slices.Contains(kernel, toTop)
	case slices.Contains(features, top):
		if toTop == top {
			// The service does not import its pages, and the pages can import the service.
			return sub != "" || !strings.HasSuffix(to, "api") && !strings.HasSuffix(to, "web")
		}
		// A part of a feature that runs on the computer of a person, as notesync, asks the server.
		return slices.Contains(kernel, toTop) || sub != "" && to == "client"
	}
	return false
}

func TestImports(t *testing.T) {
	for _, p := range packages(t) {
		from := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		if from == "arch" {
			continue
		}
		top, sub, _ := strings.Cut(from, "/")
		known := top == "" || top == "cmd" || top == "examples" || top == "full" || top == "client" || slices.Contains(kernel, top) || slices.Contains(features, top)
		if !known {
			t.Errorf("%s: add this package to the tables of this test", p.ImportPath)
			continue
		}
		for _, imp := range p.Imports {
			if to, ok := strings.CutPrefix(imp, module); ok && !allowed(from, strings.TrimPrefix(to, "/")) {
				t.Errorf("%s must not import %s", p.ImportPath, imp)
			}
			if sub == "" && slices.Contains(features, top) && slices.Contains(outside, imp) {
				t.Errorf("%s is a service and must not import %s", p.ImportPath, imp)
			}
		}
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"note", "db", true},
		{"note", "post", false},
		{"note", "note/noteapi", false},
		{"note/noteapi", "note", true},
		{"note/noteapi", "post", false},
		{"db/sqlite", "db", true},
		{"db", "note", false},
		{"", "note", false},
		{"full", "note", true},
		{"client", "errs", true},
		{"client", "note", false},
		{"note/notesync", "client", true},
		{"note", "client", false},
	} {
		if got := allowed(c.from, c.to); got != c.want {
			t.Errorf("allowed(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestNoInternalFolder(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() && d.Name() == "internal" {
			t.Errorf("%s: learn3 has no internal folders", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

package full_test

import (
	"encoding/json/v2"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
)

var update = flag.Bool("update", false, "write the list of the API again")

// TestNames compares the routes of the API and their members with testdata/api.txt. A line in this file is a promise to other programs: after version 1.0 it stays.
func TestNames(t *testing.T) {
	withDB(t, full.Options{}, func(t *testing.T, _ *db.DB, site *full.Site, _ string) {
		w := httptest.NewRecorder()
		site.App.Handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/openapi.json", nil))
		var doc struct {
			Paths      map[string]map[string]operation `json:"paths"`
			Components struct {
				Schemas map[string]schema `json:"schemas"`
			} `json:"components"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		var lines []string
		for path, methods := range doc.Paths {
			for method, o := range methods {
				lines = append(lines, o.lines(strings.ToUpper(method)+" "+strings.TrimPrefix(path, "/api/v1"))...)
			}
		}
		for name, s := range doc.Components.Schemas {
			lines = append(lines, s.lines(name)...)
		}
		slices.Sort(lines)

		const file = "testdata/api.txt"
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
			if !slices.Contains(lines, l) {
				t.Errorf("gone or changed: %s", l)
			}
		}
		for _, l := range lines {
			if !slices.Contains(kept, l) {
				t.Errorf("new: %s", l)
			}
		}
		if t.Failed() {
			t.Log("a program can use each of these lines. If the change is right, run: go test ./full -run TestNames -update")
		}
	})
}

type operation struct {
	Security   []map[string][]string `json:"security"`
	Parameters []struct {
		In     string `json:"in"`
		Name   string `json:"name"`
		Schema schema `json:"schema"`
	} `json:"parameters"`
	Body struct {
		Content map[string]struct {
			Schema schema `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]struct {
			Schema schema `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

// lines has one line for the scope of a route, one for each thing that it takes, and one for its answer.
func (o operation) lines(route string) (out []string) {
	scope := "no token"
	for _, s := range o.Security {
		scope = "token " + strings.Join(s["token"], " ")
	}
	out = append(out, route+" "+scope)
	for _, p := range o.Parameters {
		out = append(out, fmt.Sprintf("%s takes %s %s: %s", route, p.In, p.Name, p.Schema.kind()))
	}
	for kind, c := range o.Body.Content {
		if kind != "application/json" {
			out = append(out, route+" takes "+kind)
		}
		out = append(out, c.Schema.lines(route+" takes body ")...)
	}
	for status, r := range o.Responses {
		if status == "default" {
			continue
		}
		answer := "nothing"
		for _, c := range r.Content {
			answer = c.Schema.kind()
		}
		out = append(out, route+" gives "+status+" "+answer)
	}
	return out
}

type schema struct {
	Ref        string            `json:"$ref"`
	Type       string            `json:"type"`
	Format     string            `json:"format"`
	Encoding   string            `json:"contentEncoding"`
	Items      *schema           `json:"items"`
	Values     *schema           `json:"additionalProperties"`
	Properties map[string]schema `json:"properties"`
	Required   []string          `json:"required"`
	AnyOf      []schema          `json:"anyOf"`
}

func (s schema) kind() string {
	switch {
	case s.Ref != "":
		return s.Ref[strings.LastIndex(s.Ref, "/")+1:]
	case s.AnyOf != nil:
		return s.AnyOf[0].kind() + " or null"
	case s.Items != nil:
		return "list of " + s.Items.kind()
	case s.Values != nil:
		return "map of " + s.Values.kind()
	case s.Format+s.Encoding != "":
		return s.Format + s.Encoding
	case s.Type == "":
		return "any"
	}
	return s.Type
}

// lines has one line for each member, and for the members of a type that has no name.
func (s schema) lines(name string) (out []string) {
	for s.Items != nil {
		s = *s.Items
	}
	for _, member := range slices.Sorted(maps.Keys(s.Properties)) {
		p := s.Properties[member]
		dot := "."
		if strings.HasSuffix(name, " ") {
			dot = ""
		}
		line := name + dot + member + ": " + p.kind()
		if slices.Contains(s.Required, member) {
			line += ", always"
		}
		out = append(out, line)
		out = append(out, p.lines(name+dot+member)...)
	}
	return out
}

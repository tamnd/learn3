package full_test

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/library"
	"github.com/tamnd/learn3/library/pack"
)

// TestMeasureSections measures how long the server needs for a section of a book. Set LEARN3_MEASURE to the path of a pack with a complete subject.
//
// The times here and in TestMeasureTopics are of the handler, with the frame of the page and without the network.
func TestMeasureSections(t *testing.T) {
	name := os.Getenv("LEARN3_MEASURE")
	if !strings.HasSuffix(name, ".pack") {
		t.Skip("set LEARN3_MEASURE to the path of a pack")
	}
	each(t, func(t *testing.T, site *full.Site, _ string) {
		m := enterAll(t, site)
		p, err := pack.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if _, err := site.Library.Add(t.Context(), p, library.AddOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Logf("the pack is there after %v", time.Since(start).Round(time.Second))

		// 200 sections, the same ones in each run.
		e, err := site.Library.Current(t.Context(), p.Info.Subject)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, v := range e.Volumes {
			for _, c := range v.Chapters {
				for _, s := range c.Sections {
					paths = append(paths, s.Path)
				}
			}
		}
		rand.New(rand.NewPCG(1, 2)).Shuffle(len(paths), func(i, j int) { paths[i], paths[j] = paths[j], paths[i] })
		paths = paths[:min(200, len(paths))]
		var pages []string
		notes, questions, attempts := 0, 0, 0
		subject := e.Info.Subject
		for _, path := range paths {
			pages = append(pages, "/"+subject+"/"+path)
			section := "section:" + subject + "/" + path
			m.api("kim", "PUT /progress/sections", map[string]any{"section": section}, nil)
			m.api("kim", "POST /notes", map[string]any{"text": "I read this with $x^2$.", "place": map[string]any{"ref": section}}, nil)
			notes++
			items, err := site.Library.Items(t.Context(), e, path)
			if err != nil {
				t.Fatal(err)
			}
			theorems, exercises := 0, 0
			for _, i := range items {
				switch is := e.Info.Kinds[i.Kind].Is; {
				case is == pack.Exercise && exercises < 5:
					exercises++
					attempts++
					m.api("kim", "POST /practice", map[string]any{"exercise": "exercise:" + subject + "/" + i.Label, "text": "I begin with $x = 1$."}, nil)
				case is == pack.Statement && theorems < 3:
					theorems++
					notes++
					questions++
					about := "stmt:" + subject + "/" + i.Label
					m.api("kim", "POST /notes", map[string]any{"text": "Think of $n = 2$.", "place": map[string]any{"ref": about}}, nil)
					m.api("lan", "POST /threads", map[string]any{"title": "Why is this true?", "text": "I do not see it.", "about": about, "lang": "en"}, nil)
				}
			}
		}
		if err := site.App.Bus().Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Logf("%d sections with %d notes and %d attempts of the reader, and %d questions of another person", len(paths), notes, attempts, questions)

		m.times("a section for a visitor", "", pages)
		m.times("a section with notes and marks", "kim", pages)
	})
}

// TestMeasureTopics measures how long the server needs for a topic with 50 messages. It runs when LEARN3_MEASURE is set.
func TestMeasureTopics(t *testing.T) {
	if os.Getenv("LEARN3_MEASURE") == "" {
		t.Skip("LEARN3_MEASURE is not set")
	}
	each(t, func(t *testing.T, site *full.Site, _ string) {
		m := enterAll(t, site)
		// A circle with 20 topics. Each has 50 messages of three people.
		var group struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		}
		m.api("kim", "POST /groups", map[string]any{"name": "Topology"}, &group)
		at := "/groups/" + group.ID
		m.api("kim", "POST "+at+"/invites", map[string]any{"uses": 5}, &group)
		for _, who := range []string{"lan", "minh"} {
			m.api(who, "POST "+at+"/join", map[string]any{"code": group.Code}, nil)
		}
		var channels struct {
			Items []struct {
				ID   string `json:"id"`
				Kind string `json:"kind"`
			} `json:"items"`
		}
		m.api("kim", "GET "+at+"/channels", nil, &channels)
		chat := channels.Items[slices.IndexFunc(channels.Items, func(c struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		}) bool {
			return c.Kind == "chat"
		})].ID
		var topics []string
		for n := range 20 {
			var first struct {
				ID    string `json:"id"`
				Topic string `json:"topic"`
			}
			m.api("lan", "POST /chat/"+chat+"/messages", map[string]any{"name": fmt.Sprintf("Topic %d", n), "text": "Who has an idea for this?"}, &first)
			for i := 1; i < 50; i++ {
				who := []string{"kim", "lan", "minh"}[i%3]
				m.api(who, "POST /chat/"+chat+"/messages", map[string]any{"topic": first.Topic, "text": fmt.Sprintf("Look at $x^{%d} + y^2 = 1$, and then at the case where both are zero.", i)}, nil)
			}
			topics = append(topics, "/topics/"+first.Topic)
		}

		m.times("a topic with 50 messages", "kim", topics)
	})
}

// enterAll adds two people to kim, whom each site has, and signs the three in.
func enterAll(t *testing.T, site *full.Site) *pageTimes {
	t.Helper()
	m := &pageTimes{t: t, handler: site.App.Handler(), tokens: map[string]string{}}
	for _, who := range []string{"kim", "lan", "minh"} {
		if who != "kim" {
			if _, err := site.Accounts.Add(t.Context(), who, who, secret, account.Member); err != nil {
				t.Fatal(err)
			}
		}
		var in struct {
			Token string `json:"token"`
		}
		m.api("", "POST /account/signin", map[string]any{"handle": who, "password": secret}, &in)
		m.tokens[who] = in.Token
	}
	return m
}

// pageTimes calls the handler of a site without a network.
type pageTimes struct {
	t       *testing.T
	handler http.Handler
	tokens  map[string]string
}

func (m *pageTimes) request(who, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(m.t.Context(), method, path, strings.NewReader(body))
	if who != "" {
		r.Header.Set("Authorization", "Bearer "+m.tokens[who])
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	m.handler.ServeHTTP(w, r)
	return w
}

func (m *pageTimes) api(who, route string, in, out any) {
	m.t.Helper()
	method, path, _ := strings.Cut(route, " ")
	body := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			m.t.Fatal(err)
		}
		body = string(b)
	}
	w := m.request(who, method, "/api/v1"+path, body)
	if w.Code/100 != 2 {
		m.t.Fatalf("%s gives %d %s", route, w.Code, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			m.t.Fatal(err)
		}
	}
}

// times opens the pages in turn until it has 1,000 requests, and shows the median and the time that 95 percent of the requests need.
func (m *pageTimes) times(what, who string, pages []string) {
	m.t.Helper()
	type one struct {
		page string
		time time.Duration
		size int
	}
	var all []one
	for len(all) < 1000 {
		for _, page := range pages {
			start := time.Now()
			w := m.request(who, http.MethodGet, page, "")
			took := time.Since(start)
			if w.Code != http.StatusOK {
				m.t.Fatalf("%s gives %d", page, w.Code)
			}
			all = append(all, one{page, took, w.Body.Len()})
		}
	}
	slices.SortFunc(all, func(a, b one) int { return cmp.Compare(a.time, b.time) })
	last := all[len(all)-1]
	at := func(part float64) time.Duration {
		return all[int(part*float64(len(all)))].time.Round(100 * time.Microsecond)
	}
	m.t.Logf("%-32s %4d requests, median %v, p95 %v, the slowest %v is %s with %d KB", what, len(all), at(0.5), at(0.95), last.time.Round(100*time.Microsecond), last.page, last.size>>10)
}

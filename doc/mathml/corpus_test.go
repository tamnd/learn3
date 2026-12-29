package mathml_test

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"maps"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tamnd/learn3/doc"
	"github.com/tamnd/learn3/doc/mathml"
)

// TestCorpus converts all formulas of a file, one JSON object with "s", "d" and "n" on each line. It runs only when LEARN3_FORMULAS names the file.
func TestCorpus(t *testing.T) {
	name := os.Getenv("LEARN3_FORMULAS")
	if name == "" {
		t.Skip("LEARN3_FORMULAS is not set")
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := mathml.New(map[string]string{`\R`: `\mathbb{R}`, `\C`: `\mathbb{C}`, `\Q`: `\mathbb{Q}`, `\Z`: `\mathbb{Z}`, `\N`: `\mathbb{N}`, `\F`: `\mathbb{F}`})
	if err != nil {
		t.Fatal(err)
	}
	type formula struct {
		TeX     string `json:"s"`
		Display bool   `json:"d"`
		Uses    int    `json:"n"`
	}
	type failure struct {
		n, uses int
		example string
	}
	var (
		mu          sync.Mutex
		all, uses   int
		bad, badUse int
		times       []time.Duration
		reasons     = map[string]failure{}
		wg          sync.WaitGroup
		lines       = make(chan [][]byte, 16)
	)
	start := time.Now()
	for range 6 {
		wg.Go(func() {
			for batch := range lines {
				for _, line := range batch {
					var x formula
					if err := json.Unmarshal(line, &x); err != nil {
						t.Error(err)
						continue
					}
					began := time.Now()
					_, err := m.MathML(x.TeX, x.Display)
					took := time.Since(began)
					mu.Lock()
					all, uses, times = all+1, uses+x.Uses, append(times, took)
					if err != nil {
						bad, badUse = bad+1, badUse+x.Uses
						why := err.Error()
						if e, ok := errors.AsType[*doc.MathError](err); ok {
							why = e.Message
						}
						r := reasons[why]
						reasons[why] = failure{r.n + 1, r.uses + x.Uses, x.TeX}
					}
					mu.Unlock()
				}
			}
		})
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	var batch [][]byte
	for sc.Scan() {
		if batch = append(batch, slices.Clone(sc.Bytes())); len(batch) == 1000 {
			lines <- batch
			batch = nil
		}
	}
	lines <- batch
	close(lines)
	wg.Wait()
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if all == 0 {
		t.Fatal("the file has no formula")
	}
	total := time.Since(start).Round(time.Millisecond)
	slices.Sort(times)
	t.Logf("%d formulas in %v, median %v, p95 %v, the slowest took %v", all, total, times[all/2], times[all*95/100], times[all-1])
	t.Logf("%d of them have an error (%.4f%%), and %d of %d uses (%.4f%%)", bad, 100*float64(bad)/float64(all), badUse, uses, 100*float64(badUse)/float64(uses))
	names := slices.SortedFunc(maps.Keys(reasons), func(a, b string) int { return reasons[b].uses - reasons[a].uses })
	for _, why := range names[:min(len(names), 25)] {
		r := reasons[why]
		t.Logf("%6d formulas, %6d uses: %s, as in %.120q", r.n, r.uses, why, r.example)
	}
}

package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db/dbtest"
)

// TestMeasureStart measures the time from the start of the program to the first page of the library. Set LEARN3_MEASURE to the path of a pack with a complete subject.
func TestMeasureStart(t *testing.T) {
	name := os.Getenv("LEARN3_MEASURE")
	if filepath.Ext(name) != ".pack" {
		t.Skip("set LEARN3_MEASURE to the path of a pack")
	}
	for _, kind := range []string{"sqlite", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			database := "sqlite:learn3.db"
			if kind == "postgres" {
				database = dbtest.Address(t)
			}
			where := []string{"--data", t.TempDir(), "--database", database}
			for _, args := range [][]string{{"migrate"}, {"pack", "add", "--yes", name}} {
				var out bytes.Buffer
				if err := run(t.Context(), slices.Concat(args[:min(2, len(args))], where, args[min(2, len(args)):]), none, strings.NewReader(""), &out, &out); err != nil {
					t.Fatalf("learn3 %s: %v\n%s", args[0], err, &out)
				}
			}
			var all []time.Duration
			for range 10 {
				start := time.Now()
				c := launch(t, where...)
				answer, err := http.Get(c.base + "/library")
				if err != nil {
					c.kill()
					t.Fatal(err)
				}
				answer.Body.Close()
				all = append(all, time.Since(start))
				c.kill()
				if answer.StatusCode != http.StatusOK {
					t.Fatalf("the library gives %s", answer.Status)
				}
			}
			slices.Sort(all)
			t.Logf("start to the first page: median %v, the slowest of %d is %v", all[len(all)/2].Round(time.Millisecond), len(all), all[len(all)-1].Round(time.Millisecond))
		})
	}
}

package id

import (
	"encoding/json/v2"
	"math"
	"sync"
	"testing"
	"time"
)

func TestText(t *testing.T) {
	for _, i := range []ID{0, 1, 31, 32, 1 << 40, math.MaxInt64} {
		s := i.String()
		got, err := Parse(s)
		if err != nil || got != i {
			t.Errorf("Parse(%q) = %d, %v, want %d", s, got, err, i)
		}
	}
	for _, s := range []string{"", "0", "zzzzzzzzzzzzz", "000000000000u", "00000000000000", "000000000000é"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) gives no error", s)
		}
	}
	if a, _ := Parse("01K3V9Q2M7XAO"); a != must(t, "01k3v9q2m7xa0") {
		t.Error("upper case and the letter O are not read as in Crockford base32")
	}
}

func must(t *testing.T, s string) ID {
	t.Helper()
	i, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func TestSourceGoesUp(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	s, err := NewSource(3, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	last := s.Next()
	if !last.Time().Equal(now) {
		t.Errorf("Time = %v, want %v", last.Time(), now)
	}
	for k := range 3 * seqMax {
		if k == seqMax/2 {
			now = now.Add(-time.Hour) // the clock goes back
		}
		i := s.Next()
		if i <= last {
			t.Fatalf("id %d after %d", i, last)
		}
		if i.String() <= last.String() {
			t.Fatalf("text %s after %s", i, last)
		}
		last = i
	}
}

func TestSourceIsSafe(t *testing.T) {
	s, _ := NewSource(0, nil)
	var mu sync.Mutex
	seen := map[ID]bool{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				i := s.Next()
				mu.Lock()
				if seen[i] {
					t.Errorf("the id %d was made two times", i)
				}
				seen[i] = true
				mu.Unlock()
			}
		})
	}
	wg.Wait()
}

func TestNode(t *testing.T) {
	for _, n := range []int{-1, MaxNode + 1} {
		if _, err := NewSource(n, nil); err == nil {
			t.Errorf("NewSource(%d) gives no error", n)
		}
	}
}

func TestAt(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	s, _ := NewSource(MaxNode, func() time.Time { return now })
	i := s.Next()
	if At(now) > i || At(now.Add(time.Millisecond)) <= i {
		t.Error("At does not cut the ids at the moment")
	}
}

func TestJSON(t *testing.T) {
	type row struct {
		ID ID `json:"id"`
	}
	b, err := json.Marshal(row{ID: 1 << 60})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":"1000000000000"}`; string(b) != want {
		t.Errorf("JSON = %s, want %s", b, want)
	}
	var r row
	if err := json.Unmarshal(b, &r); err != nil || r.ID != 1<<60 {
		t.Errorf("read back %d, %v", r.ID, err)
	}
}

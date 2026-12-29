package learn3_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/httpx"
)

// counting has a page that counts its words, and calls between after the first count.
type counting struct {
	*words
	between func(w http.ResponseWriter)
}

func (c *counting) Routes(m *httpx.Mux) {
	page := func(w http.ResponseWriter, r *http.Request) error {
		for i := range 2 {
			err := c.db.Read(r.Context(), func(tx *db.Tx) error {
				n, err := tx.One[int]("SELECT COUNT(*) FROM counting")
				if err == nil {
					w.Header().Add("X-Words", fmt.Sprint(n))
				}
				return err
			})
			if err != nil {
				return err
			}
			if i == 0 {
				c.between(w)
			}
		}
		_, err := fmt.Fprint(w, "ok")
		return err
	}
	m.Page("GET /count", page)
	m.Page("POST /count", page, httpx.Open())
}

// All services that make one page read the same state, and an answer that is on its way does not keep a transaction.
func TestAPageReadsInOneTransaction(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		c := &counting{words: newWords(d, "counting")}
		app := newApp(t, d, c)
		add := func() {
			if err := c.add(t.Context(), 1, "a"); err != nil {
				t.Error(err)
			}
		}
		for _, x := range []struct {
			what, method string
			between      func(http.ResponseWriter)
			want         int // more words in the second count
		}{
			{"a page", "GET", func(http.ResponseWriter) { add() }, 0},
			{"a form", "POST", func(http.ResponseWriter) { add() }, 1},
			{"a page after its first bytes", "GET", func(w http.ResponseWriter) { fmt.Fprint(w, "."); add() }, 1},
			{"a stream", "GET", func(w http.ResponseWriter) {
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
				add()
			}, 1},
		} {
			c.between = x.between
			w := httptest.NewRecorder()
			app.Handler().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), x.method, "/count", nil))
			n := w.Header()["X-Words"]
			if len(n) != 2 {
				t.Fatalf("%s gives %d and %v", x.what, w.Code, n)
			}
			a, errA := strconv.Atoi(n[0])
			b, errB := strconv.Atoi(n[1])
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			if b-a != x.want {
				t.Errorf("%s counts %d words and then %d", x.what, a, b)
			}
		}
	})
}

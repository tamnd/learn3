package chatweb

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/chat"
)

// The first message of a day has the day above it and its own head. The day is the one of the viewer.
func TestDays(t *testing.T) {
	list := make([]item, 4)
	for i, at := range []string{"2026-03-01T16:30:00Z", "2026-03-01T16:58:00Z", "2026-03-01T17:01:00Z", "2026-03-02T09:00:00Z"} {
		sent, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		list[i] = item{Message: chat.Message{At: sent}, Joined: i == 2}
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r = r.WithContext(access.With(r.Context(), access.Viewer{Zone: "Asia/Ho_Chi_Minh"}))
	days(r, list)
	for i, want := range []string{"2026-03-01", "", "2026-03-02", ""} {
		got := ""
		if !list[i].Day.IsZero() {
			got = list[i].Day.Format(time.DateOnly)
		}
		if got != want || list[i].Joined {
			t.Errorf("message %d has the day %q and joined %t, want %q", i, got, list[i].Joined, want)
		}
	}
}

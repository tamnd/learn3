// Package pace limits how fast one person or one address can do something.
//
// The numbers are in memory, so a new start of the program forgets them. That is good enough against a program that sends hundreds of texts, and it costs no write.
package pace

import (
	"sync"
	"time"

	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
)

// Limiter limits the speed of each key. A key can use Burst at once, and gets PerMinute more in each minute.
type Limiter struct {
	PerMinute int
	Burst     int

	mu    sync.Mutex
	keys  map[string]bucket
	clean time.Time
}

type bucket struct {
	left float64
	at   time.Time
}

// Take uses n of the limit of a key. It returns 0, or the time to wait when the limit is used up.
func (l *Limiter) Take(key string, n int) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	perSecond := float64(l.PerMinute) / 60
	if l.keys == nil {
		l.keys = map[string]bucket{}
	}
	if now.Sub(l.clean) > time.Minute {
		// Forget the keys that are full again.
		for k, b := range l.keys {
			if b.left+now.Sub(b.at).Seconds()*perSecond >= float64(l.Burst) {
				delete(l.keys, k)
			}
		}
		l.clean = now
	}
	b, ok := l.keys[key]
	if !ok {
		b = bucket{float64(l.Burst), now}
	}
	b.left = min(float64(l.Burst), b.left+now.Sub(b.at).Seconds()*perSecond)
	b.at = now
	need := min(float64(n), float64(l.Burst)) // a cost above the burst must not wait for all time
	if b.left < need {
		l.keys[key] = b
		return time.Duration((need - b.left) / perSecond * float64(time.Second))
	}
	b.left -= need
	l.keys[key] = b
	return 0
}

// Person is Take for the action of a person. The error has the kind errs.TooMany and the time to wait. A nil Limiter has no limit.
func (l *Limiter) Person(person id.ID, n int) error {
	if l == nil {
		return nil
	}
	if wait := l.Take(person.String(), n); wait > 0 {
		return errs.Later(wait, "this is too fast. Wait a moment and try again")
	}
	return nil
}

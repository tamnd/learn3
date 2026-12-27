package pace

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tamnd/learn3/errs"
)

func TestTake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &Limiter{PerMinute: 60, Burst: 3}
		for range 3 {
			if w := l.Take("kim", 1); w != 0 {
				t.Fatal("a wait inside the burst:", w)
			}
		}
		if w := l.Take("kim", 1); w != time.Second {
			t.Error("the wait is", w)
		}
		if w := l.Take("lan", 1); w != 0 {
			t.Error("another key has to wait too")
		}
		time.Sleep(2 * time.Second)
		if l.Take("kim", 2) != 0 || l.Take("kim", 1) == 0 {
			t.Error("two seconds must give two more")
		}
		time.Sleep(time.Hour)
		if l.Take("kim", 100) != 0 {
			t.Error("a large cost must wait only for a full burst")
		}
		if len(l.keys) != 1 {
			t.Error("the full keys are still there:", len(l.keys))
		}
	})
}

func TestPerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &Limiter{PerMinute: 6, Burst: 1}
		if err := l.Person(1, 1); err != nil {
			t.Fatal(err)
		}
		e, ok := errors.AsType[*errs.Error](l.Person(1, 1))
		if !ok || e.Kind != errs.TooMany || e.Wait != 10*time.Second {
			t.Errorf("the error is %+v", e)
		}
		if err := l.Person(2, 1); err != nil {
			t.Error(err)
		}
		if err := (*Limiter)(nil).Person(1, 1000); err != nil {
			t.Error("a nil limiter has a limit:", err)
		}
	})
}

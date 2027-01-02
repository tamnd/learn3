package full

import (
	"context"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/notify"
)

// Habits returns what a reminder and the letter of the week say to a person now. The letter goes out only on Sunday, so a test cannot wait for it.
func (s *Site) Habits(ctx context.Context, v access.Viewer) (notify.Lesson, notify.Work, error) {
	next, err := s.habits.next(ctx, v)
	if err != nil {
		return notify.Lesson{}, notify.Work{}, err
	}
	work, err := s.habits.week(ctx, v)
	return next, work, err
}

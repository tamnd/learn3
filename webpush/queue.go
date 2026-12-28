package webpush

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const (
	maxWaiting = 10000 // messages in a queue
	atOnce     = 16    // requests at the same time
	sendTime   = 40 * time.Second
	maxPause   = 30 * time.Minute
)

// pauses is how long a queue waits before it tries a message again.
var pauses = []time.Duration{5 * time.Second, time.Minute, 10 * time.Minute}

// ErrFull says that too many messages wait.
var ErrFull = errors.New("webpush: too many messages wait")

// Queue sends messages in the background and tries again after an error. The messages are in memory, so a message that waits is lost when the program stops. A site must have another place where the person finds the same thing.
type Queue struct {
	to     Sender
	log    *slog.Logger
	pauses []time.Duration

	ctx     context.Context
	stop    context.CancelFunc
	slots   chan struct{}
	mu      sync.Mutex
	waiting int
	closed  bool
	wg      sync.WaitGroup
}

// NewQueue returns a queue in front of a sender. Close it at the end.
func NewQueue(to Sender, log *slog.Logger) *Queue {
	q := &Queue{to: to, log: log, pauses: pauses, slots: make(chan struct{}, atOnce)}
	q.ctx, q.stop = context.WithCancel(context.Background())
	return q
}

// Send puts a message into the queue and returns at once.
func (q *Queue) Send(_ context.Context, m Message) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.waiting >= maxWaiting {
		return ErrFull
	}
	q.waiting++
	q.wg.Go(func() {
		q.send(m)
		q.mu.Lock()
		defer q.mu.Unlock()
		q.waiting--
	})
	return nil
}

func (q *Queue) send(m Message) {
	for i := 0; ; i++ {
		err := q.try(m)
		if err == nil {
			return
		}
		if errors.Is(err, ErrGone) {
			if m.Gone != nil {
				m.Gone()
			}
			return
		}
		status, bad := errors.AsType[*StatusError](err)
		if bad && !status.again() || i == len(q.pauses) || q.ctx.Err() != nil {
			q.log.Warn("a push message did not go out", "error", err, "tries", i+1)
			return
		}
		pause := q.pauses[i]
		if bad {
			pause = min(max(pause, status.After), maxPause)
		}
		select {
		case <-time.After(pause):
		case <-q.ctx.Done():
		}
	}
}

func (q *Queue) try(m Message) error {
	select {
	case q.slots <- struct{}{}:
		defer func() { <-q.slots }()
	case <-q.ctx.Done():
		return q.ctx.Err()
	}
	ctx, cancel := context.WithTimeout(q.ctx, sendTime)
	defer cancel()
	return q.to.Send(ctx, m)
}

// Close takes no more messages, and gives the ones in the queue the time of the context.
func (q *Queue) Close(ctx context.Context) error {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	done := make(chan struct{})
	go func() { q.wg.Wait(); close(done) }()
	defer q.stop()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		q.stop()
		<-done
		return ctx.Err()
	}
}

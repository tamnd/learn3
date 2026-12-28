// Package reviewterm shows the cards of a person in a terminal. It asks a site for them and sends the answers back.
package reviewterm

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tamnd/learn3/client"
	"github.com/tamnd/learn3/doc/plain"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
	"github.com/tamnd/learn3/review"
)

// Options say how the cards look.
type Options struct {
	// Width is the length of a line. The default is 80.
	Width int
	// More goes on after the minutes of the day are over.
	More bool
	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

const (
	help  = "Press Enter to see the answer. Then type how well you knew it: 1 no, 2 hardly, 3 yes, 4 easily.\nType u to take back the last answer, and q to stop.\n"
	ask   = "Did you know it? 1 no, 2 hardly, 3 yes, 4 easily: "
	batch = 50 // the answers in one request
)

// errStop says that the person wants to stop, or that there is no more input.
var errStop = errors.New("stop")

type card struct {
	review.Card
	Face review.Face `json:"face"`
}

type plan struct {
	Items   []card    `json:"items"`
	Minutes int       `json:"minutes"`
	Rest    int       `json:"rest"`
	Next    time.Time `json:"next"`
	Undo    bool      `json:"undo"`
}

type answers struct {
	Answers []review.Answer `json:"answers"`
}

type session struct {
	c     *client.Client
	out   io.Writer
	opt   Options
	lines <-chan string

	cards []card
	seen  map[id.ID]card  // the cards with an answer, as they were before it
	queue []review.Answer // that the site does not have yet
}

// Run shows the cards for now, one after the other, until there are no more or the person stops. When the site does not answer, Run keeps the answers and sends them later. The error says how many of them did not reach the site at the end.
func Run(ctx context.Context, c *client.Client, in io.Reader, out io.Writer, opt Options) error {
	if opt.Width <= 0 {
		opt.Width = 80
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &session{c: c, out: out, opt: opt, lines: read(ctx, in), seen: map[id.ID]card{}}
	err := s.run(ctx)
	if errors.Is(err, errStop) {
		err = nil
	}
	if len(s.queue) > 0 {
		// The person can stop with Ctrl+C, and the answers must still go to the site.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if lost := s.send(ctx); lost != nil && err == nil {
			err = lost
		}
		if n := len(s.queue); n > 0 {
			err = fmt.Errorf("the site did not get your last %s, so the same cards come back: %w", many(n, "answer"), err)
		}
	}
	return err
}

// read gives the lines of the input, so that the end of the context can stop the wait for a line.
func read(ctx context.Context, in io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		for scan := bufio.NewScanner(in); scan.Scan(); {
			select {
			case lines <- strings.ToLower(strings.TrimSpace(scan.Text())):
			case <-ctx.Done():
				return
			}
		}
	}()
	return lines
}

func (s *session) line(ctx context.Context) (string, error) {
	select {
	case line, ok := <-s.lines:
		if !ok || line == "q" {
			return "", errStop
		}
		return line, nil
	case <-ctx.Done():
		return "", errStop
	}
}

func (s *session) say(format string, args ...any) { fmt.Fprintf(s.out, format, args...) }

func (s *session) plan(ctx context.Context) (plan, error) {
	route := "GET /api/v1/review"
	if s.opt.More {
		route += "?more=true"
	}
	p, err := s.c.Do[plan](ctx, route, nil)
	s.cards = p.Items
	return p, err
}

func (s *session) run(ctx context.Context) error {
	for first := true; ; first = false {
		p, err := s.plan(ctx)
		if err != nil {
			return err
		}
		if len(s.cards) == 0 {
			s.end(p, first)
			return nil
		}
		if first {
			s.say("%s, about %s.\n%s", many(len(s.cards), "card"), many(p.Minutes, "minute"), help)
		}
		for len(s.cards) > 0 {
			if err := s.card(ctx); err != nil {
				return err
			}
		}
		if err := s.send(ctx); err != nil {
			return err // a new plan would have the cards again whose answers wait here
		}
	}
}

// end says why there is no card.
func (s *session) end(p plan, first bool) {
	switch {
	case p.Rest > 0:
		s.say("\nThat is enough for today. %s for another day. Use --more to go on.\n", waits(p.Rest))
	case first && p.Next.IsZero() && !p.Undo:
		s.say("You have no cards. Mark a section as read on %s, and make cards from it at its end. You can also write a card in a note.\n", s.c.Site())
	default:
		s.say("\nThere are no more cards for now.")
		if !p.Next.IsZero() {
			s.say(" The next one comes back on %s.", p.Next.In(s.opt.Now().Location()).Format("2 January at 15:04"))
		}
		s.say("\n")
	}
}

func many(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

func waits(n int) string {
	if n == 1 {
		return "1 card waits"
	}
	return fmt.Sprintf("%d cards wait", n)
}

// card shows the first card and takes the answer to it.
func (s *session) card(ctx context.Context) error {
	c := s.cards[0]
	start := s.opt.Now()
	s.say("\n%s left\n\n", many(len(s.cards), "card"))
	switch c.Source.Kind {
	case ref.Concept:
		s.say("What is this?\n\n")
	case ref.Statement:
		s.say("What does it say?\n\n")
	}
	s.say("%s\n\nEnter shows the answer: ", plain.Text(c.Face.Front, s.opt.Width))
	line, err := s.line(ctx)
	if err != nil {
		return err
	}
	if line == "u" {
		return s.undo(ctx)
	}
	s.say("\n%s\n\n", plain.Text(c.Face.Back, s.opt.Width))
	if strings.HasPrefix(c.Face.URL, "/") {
		s.say("%s%s\n\n", s.c.Site(), plain.Clean(c.Face.URL))
	}
	for {
		s.say(ask)
		if line, err = s.line(ctx); err != nil {
			return err
		}
		if line == "u" {
			return s.undo(ctx)
		}
		if len(line) == 1 && line[0] >= '1' && line[0] <= '4' {
			break
		}
		s.say("Type 1, 2, 3 or 4.\n")
	}
	now := s.opt.Now()
	s.queue = append(s.queue, review.Answer{Card: c.ID, Grade: review.Grade(line[0] - '0'), Count: c.Reps, At: now, Took: int(now.Sub(start).Milliseconds())})
	s.cards, s.seen[c.ID] = s.cards[1:], c
	if err := s.send(ctx); err != nil {
		if errs.KindOf(err) != errs.Internal {
			return err
		}
		s.say("The site does not answer. Your answer is kept here, and it goes to the site with the next one.\n")
	}
	return nil
}

// send gives the answers to the site.
func (s *session) send(ctx context.Context) error {
	for len(s.queue) > 0 {
		n := min(len(s.queue), batch)
		if _, err := s.c.Do[struct{}](ctx, "POST /api/v1/review/answers", answers{s.queue[:n]}); err != nil {
			return err
		}
		s.queue = s.queue[n:]
	}
	return nil
}

// undo takes back the last answer, and its card is the next one.
func (s *session) undo(ctx context.Context) error {
	if n := len(s.queue); n > 0 {
		s.cards = append([]card{s.seen[s.queue[n-1].Card]}, s.cards...)
		s.queue = s.queue[:n-1]
		return nil
	}
	old, err := s.c.Do[review.Card](ctx, "POST /api/v1/review/undo", nil)
	switch errs.KindOf(err) {
	case errs.NotFound, errs.Conflict, errs.Invalid:
		s.say("There is no answer that you can take back.\n")
		return nil
	}
	if err != nil {
		return err
	}
	if c, ok := s.seen[old.ID]; ok {
		s.cards = append([]card{{old, c.Face}}, s.cards...)
		return nil
	}
	// The answer is from another time or from another device.
	_, err = s.plan(ctx)
	return err
}

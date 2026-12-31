package review

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

const (
	usualMinutes = 10               // in a day
	mostMinutes  = 240              // in a day
	usualTime    = 15 * time.Second // for one card, until there are enough answers
	mostTime     = 2 * time.Minute  // for one answer. After that, the person did something else
	soon         = 20 * time.Minute // a card in learning can come this much too early when nothing else is left
	morning      = 4                // the hour when a new day begins, so that an evening can be long
	forNew       = 4                // a new card uses the time of so many others, because it comes back often in its first days
	between      = 3                // so many cards come before a new one
	mostDue      = 2000             // that one plan looks at
	mostNew      = 100
	mostAnswers  = 200 // at once
	oldest       = 30 * 24 * time.Hour
)

// Settings has the choices of a person.
type Settings struct {
	Minutes int    `json:"minutes"`       // for the cards of a day
	Zone    string `json:"zone,omitzero"` // the time zone of the person, as Asia/Ho_Chi_Minh. It says when a day begins, when the account of the person has no time zone. Without both, the zone is UTC
}

func settings(tx *db.Tx, person id.ID) (Settings, error) {
	x, err := tx.One[Settings]("SELECT minutes, zone FROM review_setting WHERE person = ?", person)
	if errs.KindOf(err) == errs.NotFound {
		return Settings{Minutes: usualMinutes}, nil
	}
	return x, err
}

// Settings returns the choices of the viewer.
func (s *Service) Settings(ctx context.Context, v access.Viewer) (x Settings, err error) {
	if !v.SignedIn() {
		return x, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		x, err = settings(tx, v.User)
		return err
	})
	return x, err
}

// Change is a change of the settings. A field that is nil stays as it is.
type Change struct {
	Minutes *int    `json:"minutes,omitempty"`
	Zone    *string `json:"zone,omitempty"`
}

// Set changes the settings of the viewer.
func (s *Service) Set(ctx context.Context, v access.Viewer, c Change) (x Settings, err error) {
	if c.Minutes != nil && (*c.Minutes < 1 || *c.Minutes > mostMinutes) {
		return x, errs.Field("minutes", "choose from 1 to %d minutes", mostMinutes)
	}
	if c.Zone != nil {
		if _, err := zone(*c.Zone); err != nil {
			return x, errs.Field("zone", "there is no time zone with this name")
		}
	}
	if err := s.may(v); err != nil {
		return x, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) (err error) {
		if x, err = settings(tx, v.User); err != nil {
			return err
		}
		if c.Minutes != nil {
			x.Minutes = *c.Minutes
		}
		if c.Zone != nil {
			x.Zone = *c.Zone
		}
		_, err = tx.Exec("INSERT INTO review_setting (person, minutes, zone) VALUES (?, ?, ?) ON CONFLICT (person) DO UPDATE SET minutes = excluded.minutes, zone = excluded.zone", v.User, x.Minutes, x.Zone)
		return err
	})
	return x, err
}

// zone finds a time zone. The name Local is the zone of the server, and no person means that.
func zone(name string) (*time.Location, error) {
	if name == "Local" || len(name) > 64 {
		return nil, errs.New(errs.Invalid, "there is no time zone with this name")
	}
	return time.LoadLocation(name)
}

// day returns the start and the end of the day of the person.
func (x Settings) day(now time.Time) (start, end time.Time) {
	where, err := zone(x.Zone)
	if err != nil {
		where = time.UTC
	}
	t := now.In(where)
	y, m, d := t.Date()
	if t.Hour() < morning {
		d--
	}
	return time.Date(y, m, d, morning, 0, 0, 0, where), time.Date(y, m, d+1, morning, 0, 0, 0, where)
}

// Plan has the cards for now, in the order in which the person sees them.
type Plan struct {
	Cards   []Card    `json:"cards"`
	Minutes int       `json:"minutes"`       // that they take, about
	Rest    int       `json:"rest"`          // the cards that wait, because the time of the day is over with the others
	Next    time.Time `json:"next,omitzero"` // when the next card comes back that is not in the plan
	Undo    bool      `json:"undo"`          // there is an answer that Undo can take back
	Done    int       `json:"done"`          // the cards with an answer of today that are not in the plan
	Right   int       `json:"right"`         // the cards of Done that the person knew each time
}

// Plan chooses the cards for now. First come the cards that the person learns at this moment. Then come the ones that they forget first, with a new card after every three. The minutes of the day, less the time that the person used already, say how many there are. A person who wants more gives the time when they said so. Then only what they used after it counts, so the plan has the minutes of one more day. The zero time means the start of the day.
func (s *Service) Plan(ctx context.Context, v access.Viewer, more time.Time) (Plan, error) {
	if !v.SignedIn() {
		return Plan{}, errSignIn
	}
	now := s.now()
	var due, fresh []row
	var used, each time.Duration
	var undo bool
	var set Settings
	var next time.Time
	var given []Given
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if set, err = settings(tx, v.User); err != nil {
			return err
		}
		set.Zone = cmp.Or(v.Zone, set.Zone)
		start, end := set.day(now)
		if due, err = tx.All[row]("SELECT "+columns+" FROM review_card WHERE person = ? AND off = 0 AND state > 0 AND due < ? ORDER BY due, id LIMIT ?", v.User, end, mostDue); err != nil {
			return err
		}
		if fresh, err = tx.All[row]("SELECT "+columns+" FROM review_card WHERE person = ? AND off = 0 AND state = 0 ORDER BY id LIMIT ?", v.User, mostNew); err != nil {
			return err
		}
		if next, err = tx.One[time.Time]("SELECT COALESCE(MIN(due), 0) FROM review_card WHERE person = ? AND off = 0 AND state > 0 AND due >= ?", v.User, end); err != nil {
			return err
		}
		ms, err := tx.One[int64]("SELECT CAST(COALESCE(SUM(took), 0) AS BIGINT) FROM review_log WHERE person = ? AND at >= ?", v.User, later(start, more))
		if err != nil {
			return err
		}
		used = time.Duration(ms) * time.Millisecond
		if given, err = tx.All[Given]("SELECT card, MIN(grade) AS grade, MAX(at) AS at FROM review_log WHERE person = ? AND at >= ? GROUP BY card", v.User, start); err != nil {
			return err
		}
		switch _, err := lastAnswer(tx, v.User, now); {
		case err == nil:
			undo = true
		case errs.KindOf(err) != errs.NotFound:
			return err
		}
		each, err = usual(tx, v.User)
		return err
	})
	if err != nil {
		return Plan{}, err
	}
	if due, fresh, err = s.present(ctx, due, fresh); err != nil {
		return Plan{}, err
	}

	var now1, near, back []row // in learning and due, in learning and soon due, and after days
	recall := map[id.ID]float64{}
	for _, x := range due {
		switch {
		case x.State == Review:
			recall[x.ID] = s.opt.Scheduler.Recall(x.Memory, now)
			back = append(back, x)
		case !x.Due.After(now):
			now1 = append(now1, x)
		case !x.Due.After(now.Add(soon)):
			near = append(near, x)
		case next.IsZero() || x.Due.Before(next):
			next = x.Due
		}
	}
	slices.SortStableFunc(back, func(a, b row) int {
		switch x, y := recall[a.ID], recall[b.ID]; {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})

	left := time.Duration(set.Minutes)*time.Minute - used
	p := Plan{Undo: undo}
	put := func(x row) { p.Cards = append(p.Cards, x.card()) }
	for _, x := range now1 {
		put(x)
		left -= each
	}
	p.Rest = len(back) + len(fresh)
	for i := 1; left > 0 && len(back)+len(fresh) > 0; i++ {
		if len(back) == 0 || len(fresh) > 0 && i%(between+1) == 0 {
			put(fresh[0])
			fresh = fresh[1:]
			left -= forNew * each
		} else {
			put(back[0])
			back = back[1:]
			left -= each
		}
		p.Rest--
	}
	for _, x := range near {
		put(x)
	}
	p.Next = next
	for _, g := range given {
		if slices.ContainsFunc(p.Cards, func(c Card) bool { return c.ID == g.Card }) {
			continue
		}
		p.Done++
		if g.Grade > Again {
			p.Right++
		}
	}
	if len(p.Cards) == 0 {
		p.Cards = []Card{}
		return p, nil
	}
	p.Minutes = max(1, int((time.Duration(len(p.Cards))*each+time.Minute/2)/time.Minute))
	return p, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// present takes out the cards of things that are not in the books any more.
func (s *Service) present(ctx context.Context, due, fresh []row) ([]row, []row, error) {
	var refs []ref.Ref
	for _, list := range [][]row{due, fresh} {
		for _, x := range list {
			if x.Front == "" {
				refs = append(refs, x.Source)
			}
		}
	}
	if len(refs) == 0 {
		return due, fresh, nil
	}
	there, err := s.opt.Current(ctx, refs...)
	if err != nil {
		return nil, nil, err
	}
	gone := func(x row) bool {
		_, ok := there[x.Source]
		return x.Front == "" && !ok
	}
	return slices.DeleteFunc(due, gone), slices.DeleteFunc(fresh, gone), nil
}

// usual returns the time that a person needs for one card.
func usual(tx *db.Tx, person id.ID) (time.Duration, error) {
	list, err := tx.All[int64]("SELECT took FROM review_log WHERE person = ? ORDER BY id DESC LIMIT 100", person)
	if err != nil || len(list) < 10 {
		return usualTime, err
	}
	sum := int64(0)
	for _, ms := range list {
		sum += ms
	}
	return max(2*time.Second, time.Duration(sum/int64(len(list)))*time.Millisecond), nil
}

// Ahead returns the time until a card comes back after each of the four grades, the one of Again first. A better grade never has a shorter time. Next can move the day a little, so the real time can be a bit different.
func (s *Service) Ahead(c Card) (out [Easy]time.Duration, err error) {
	now := s.now()
	for g := Again; g <= Easy; g++ {
		m, err := s.opt.Scheduler.Next(c.Memory, now, g)
		if err != nil {
			return out, err
		}
		if out[g-1] = m.Due.Sub(now); g > Again {
			out[g-1] = max(out[g-1], out[g-2])
		}
	}
	return out, nil
}

// Answer is the answer to a card.
type Answer struct {
	Card  id.ID     `json:"card"`
	Grade Grade     `json:"grade"`
	Count int       `json:"count"`         // the answers that the card had when the person saw it. So an answer that comes twice counts once
	At    time.Time `json:"at,omitzero"`   // when it was, for an answer without a network. The default is now
	Took  int       `json:"took,omitzero"` // milliseconds
}

// Answer stores answers in the order in which the person gave them, and returns the cards after that. An answer to a card that is gone, or that got another answer in the meantime, changes nothing.
func (s *Service) Answer(ctx context.Context, v access.Viewer, answers ...Answer) ([]Card, error) {
	if len(answers) == 0 || len(answers) > mostAnswers {
		return nil, errs.Field("answers", "send from 1 to %d answers at once", mostAnswers)
	}
	for _, a := range answers {
		if a.Grade < Again || a.Grade > Easy {
			return nil, errs.Field("grade", "choose one of these: again, hard, good, easy")
		}
	}
	if err := s.may(v); err != nil {
		return nil, err
	}
	var out []Card
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		cards := map[id.ID]row{}
		var order []id.ID
		for _, a := range answers {
			x, seen := cards[a.Card]
			if !seen {
				var err error
				if x, err = one(tx, v.User, a.Card); errs.KindOf(err) == errs.NotFound {
					continue
				} else if err != nil {
					return err
				}
				order = append(order, a.Card)
			}
			var err error
			if a.Count == x.Reps {
				if x, err = s.answer(tx, x, a); err != nil {
					return err
				}
			}
			cards[a.Card] = x
		}
		out = make([]Card, len(order))
		for i, card := range order {
			out[i] = cards[card].card()
		}
		return nil
	})
	return out, err
}

func (s *Service) answer(tx *db.Tx, x row, a Answer) (row, error) {
	now := s.now()
	at := a.At.UTC().Truncate(time.Millisecond)
	if a.At.IsZero() || at.After(now) {
		at = now
	}
	for _, first := range []time.Time{now.Add(-oldest), x.Last} {
		if at.Before(first) {
			at = first
		}
	}
	took := time.Duration(a.Took) * time.Millisecond
	if a.Took <= 0 {
		took = usualTime
	}
	before, err := x.json()
	if err != nil {
		return x, err
	}
	if x.Memory, err = s.opt.Scheduler.Next(x.Memory, at, a.Grade); err != nil {
		return x, err
	}
	if _, err := tx.Exec("INSERT INTO review_log (id, person, card, grade, at, took, before) VALUES (?, ?, ?, ?, ?, ?, ?)",
		s.opt.IDs.Next(), x.Person, x.ID, int(a.Grade), at, min(took, mostTime).Milliseconds(), before); err != nil {
		return x, err
	}
	if err := store(tx, x); err != nil {
		return x, err
	}
	return x, tell(tx, x)
}

// Given is an answer that a person gave to a card.
type Given struct {
	Card  id.ID     `json:"card"`
	Grade Grade     `json:"grade"`
	At    time.Time `json:"at"`
}

// Given returns the answers that a person gave in a time, the oldest first. The end of the time is not in it. An answer that they took back is not there.
func (s *Service) Given(ctx context.Context, v access.Viewer, from, to time.Time) (list []Given, err error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[Given]("SELECT card, grade, at FROM review_log WHERE person = ? AND at >= ? AND at < ? ORDER BY at, id", v.User, from, to)
		return err
	})
	return list, err
}

type logged struct {
	ID     id.ID
	Card   id.ID
	Before string
}

// lastAnswer finds the answer that Undo takes back: the last one, when it is from the last day and its card is still there.
func lastAnswer(tx *db.Tx, person id.ID, now time.Time) (logged, error) {
	x, err := tx.One[logged]("SELECT id, card, before FROM review_log WHERE person = ? ORDER BY id DESC LIMIT 1", person)
	if err != nil {
		return x, err
	}
	n, err := tx.One[int]("SELECT COUNT(*) FROM review_card c JOIN review_log l ON l.card = c.id WHERE l.id = ? AND l.at > ? AND c.off = 0", x.ID, now.Add(-24*time.Hour))
	if err == nil && n == 0 {
		err = errs.New(errs.NotFound, "there is no answer to take back")
	}
	return x, err
}

// Undo takes back the last answer of the viewer in the last day, and returns the card.
func (s *Service) Undo(ctx context.Context, v access.Viewer) (Card, error) {
	if err := s.may(v); err != nil {
		return Card{}, err
	}
	var x row
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		last, err := lastAnswer(tx, v.User, s.now())
		if errs.KindOf(err) == errs.NotFound {
			return errs.New(errs.Conflict, "there is no answer to take back")
		}
		if err != nil {
			return err
		}
		if x, err = one(tx, v.User, last.Card); err != nil {
			return err
		}
		x.Memory = Memory{}
		if err := json.Unmarshal([]byte(last.Before), &x.Memory); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM review_log WHERE id = ?", last.ID); err != nil {
			return err
		}
		if err := store(tx, x); err != nil {
			return err
		}
		return tell(tx, x)
	})
	return x.card(), err
}

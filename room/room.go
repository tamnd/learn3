// Package room has the study rooms of groups. The members learn at the same time with one clock: some minutes of work and then a break.
//
// The clock needs no process that runs it. The row of a room has the start and the two lengths, and each process and each page calculates the same time from them.
//
// Who is in a room is never stored. The hub of the package live knows it, with one word for what a person does. An open page calls Stay again and again, and a room that nobody calls is over. What stays is the day, the length and the largest number of people at the same time.
//
// The package does not know groups. The program says who is a member, each time.
package room

import (
	"context"
	"embed"
	"io/fs"
	"net/url"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/event"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/live"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	MinWork    = 5 // minutes
	MaxWork    = 120
	MaxRest    = 60
	MaxAddress = 500 // characters

	// Patience is how long a room stays open when nobody is there, because a page can lose its connection for a moment.
	Patience = 3 * time.Minute

	// Life is the longest time of a room. A page that a person forgot does not keep it open for days.
	Life = 12 * time.Hour

	// shown is how many rooms of the past a group sees.
	shown = 5

	// fresh is how old the time in the row can be before a call writes it again.
	fresh = time.Minute
)

// Kind is the kind of the live signal that a room opened or closed, or that somebody came, left or does another thing. Its space is the group.
const Kind = "room"

// The words for what a person does in a room.
const (
	Read      = "read"
	Cards     = "cards"
	Exercises = "exercises"
	Notes     = "notes"
)

// Doings returns these words.
func Doings() []string { return []string{Read, Cards, Exercises, Notes} }

// Room is a study room as a member of its group sees it.
type Room struct {
	ID      id.ID     `json:"id"`
	Group   ref.Card  `json:"group"`
	Began   time.Time `json:"began"`
	Ended   time.Time `json:"ended,omitzero"` // when the room is over
	Work    int       `json:"work"`           // minutes of work, and then
	Rest    int       `json:"rest"`           // minutes of break
	Most    int       `json:"most"`           // the largest number of people at the same time
	Address string    `json:"address,omitzero"`
	People  []Guest   `json:"people"` // who is there now, in the order of the names
}

// Guest is a person in a room.
type Guest struct {
	Person access.Person `json:"person"`
	Doing  string        `json:"doing"`
}

// Part is a part of the clock.
type Part struct {
	Rest   bool // the break
	Starts time.Time
	Ends   time.Time
}

// At returns the part of the clock for a moment.
func (r Room) At(now time.Time) Part {
	work, rest := time.Duration(r.Work)*time.Minute, time.Duration(r.Rest)*time.Minute
	gone := max(0, now.Sub(r.Began))
	start := r.Began.Add(gone - gone%(work+rest))
	if gone%(work+rest) < work {
		return Part{false, start, start.Add(work)}
	}
	return Part{true, start.Add(work), start.Add(work + rest)}
}

// Minutes returns how long a room was open, and at least one.
func (r Room) Minutes() int { return max(1, int(r.Ended.Sub(r.Began).Round(time.Minute)/time.Minute)) }

// Options has what the service needs from the program.
type Options struct {
	// Group returns the card of a group for one of its members. Another person gets an error. It is necessary.
	Group func(ctx context.Context, v access.Viewer, group id.ID) (ref.Card, error)

	// Members returns the ones of some people who are in a group now, in the order of their names. It is necessary.
	Members func(ctx context.Context, v access.Viewer, group id.ID, people []id.ID) ([]access.Person, error)

	// Hidden returns the people whom the viewer does not see, because one of them blocked the other.
	Hidden func(ctx context.Context, person id.ID) ([]id.ID, error)

	// Live returns the hub that knows who is there. It is necessary.
	Live func() *live.Hub

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may open a room.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Pace is the speed of a person. To open a room uses 1. The default is 10 in a minute, and 20 at once.
	Pace *pace.Limiter

	// IDs makes the ids. It is necessary.
	IDs *id.Source

	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

// Service has all actions on study rooms.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Group == nil || opt.Members == nil || opt.Live == nil || opt.IDs == nil {
		return nil, errs.New(errs.Internal, "room: the options need Group, Members, Live and IDs")
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 10, Burst: 20}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{d, opt}, nil
}

// Name returns "room".
func (*Service) Name() string { return "room" }

// Migrations returns the tables.
func (*Service) Migrations() fs.FS { return files }

// Export writes nothing, because a row does not say who was in the room.
func (*Service) Export(context.Context, id.ID, *archive.Folder) error { return nil }

// Erase deletes nothing, because the table has nothing about people.
func (*Service) Erase(*db.Tx, id.ID) error { return nil }

// Subscribe deletes the rooms of a group that was deleted.
func (s *Service) Subscribe(b *event.Bus) {
	b.On("room.gone", []string{"group.deleted"}, func(ctx context.Context, e event.Event) error {
		group, ok := e.Object.ID()
		if !ok {
			return nil
		}
		return s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("DELETE FROM room_room WHERE grp = ?", group)
			return err
		})
	})
}

// Now returns the time of the clock of the service.
func (s *Service) Now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn = errs.New(errs.SignIn, "sign in to learn with a group")
	errGone   = errs.New(errs.NotFound, "this study room does not exist, or you cannot see it")
	errOver   = errs.New(errs.Conflict, "this study room is over")
)

// row is a room in the database.
type row struct {
	ID      id.ID
	Grp     id.ID
	Began   time.Time
	Ended   time.Time
	Seen    time.Time
	Work    int
	Rest    int
	People  int
	Address string
}

const columns = "id, grp, began, ended, seen, work, rest, people, address"

// end returns when a room was over, or the zero time when it is open.
func (a row) end(now time.Time) time.Time {
	last := a.Began.Add(Life)
	switch {
	case !a.Ended.IsZero():
		return a.Ended.UTC()
	case !now.Before(last):
		if a.Seen.Before(last) {
			return a.Seen.UTC()
		}
		return last.UTC()
	case now.Sub(a.Seen) > Patience:
		return a.Seen.UTC()
	}
	return time.Time{}
}

func (a row) show(group ref.Card, now time.Time) Room {
	return Room{a.ID, group, a.Began.UTC(), a.end(now), a.Work, a.Rest, a.People, a.Address, []Guest{}}
}

func (s *Service) group(ctx context.Context, v access.Viewer, group id.ID) (ref.Card, error) {
	if !v.SignedIn() {
		return ref.Card{}, errSignIn
	}
	return s.opt.Group(ctx, v, group)
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[row]("SELECT "+columns+" FROM room_room WHERE "+where, args...)
		return err
	})
	return list, err
}

// Open returns the room that is open in a group now, and false when there is none.
func (s *Service) Open(ctx context.Context, v access.Viewer, group id.ID) (Room, bool, error) {
	card, err := s.group(ctx, v, group)
	if err != nil {
		return Room{}, false, err
	}
	list, err := s.rows(ctx, "grp = ? AND ended = 0", group)
	if err != nil || len(list) == 0 || !list[0].end(s.Now()).IsZero() {
		return Room{}, false, err
	}
	out := list[0].show(card, s.Now())
	err = s.guests(ctx, v, &out, "")
	return out, err == nil, err
}

// Past returns the last rooms of a group that are over, the newest first, and the card of the group.
func (s *Service) Past(ctx context.Context, v access.Viewer, group id.ID) ([]Room, ref.Card, error) {
	card, err := s.group(ctx, v, group)
	if err != nil {
		return nil, card, err
	}
	list, err := s.rows(ctx, "grp = ? ORDER BY began DESC, id DESC LIMIT ?", group, shown+1)
	out := []Room{}
	for _, a := range list {
		if x := a.show(card, s.Now()); !x.Ended.IsZero() && len(out) < shown {
			out = append(out, x)
		}
	}
	return out, card, err
}

// Get returns a room, also one that is over.
func (s *Service) Get(ctx context.Context, v access.Viewer, room id.ID) (Room, error) {
	a, card, err := s.find(ctx, v, room)
	if err != nil {
		return Room{}, err
	}
	out := a.show(card, s.Now())
	if out.Ended.IsZero() {
		err = s.guests(ctx, v, &out, "")
	}
	return out, err
}

func (s *Service) find(ctx context.Context, v access.Viewer, room id.ID) (row, ref.Card, error) {
	if !v.SignedIn() {
		return row{}, ref.Card{}, errSignIn
	}
	list, err := s.rows(ctx, "id = ?", room)
	if err != nil {
		return row{}, ref.Card{}, err
	}
	if len(list) == 0 {
		return row{}, ref.Card{}, errGone
	}
	card, err := s.opt.Group(ctx, v, list[0].Grp)
	if k := errs.KindOf(err); err != nil && (k == errs.NotFound || k == errs.Denied) {
		err = errGone
	}
	return list[0], card, err
}

// guests finds out who is in an open room. A viewer who does something there is in the list also when the hub did not hear it yet.
func (s *Service) guests(ctx context.Context, v access.Viewer, r *Room, doing string) error {
	words := map[id.ID]string{}
	for _, x := range s.opt.Live().Visits(r.ID) {
		words[x.Person] = x.Word
	}
	if doing != "" {
		words[v.User] = doing
	}
	if s.opt.Hidden != nil && len(words) > 0 {
		hidden, err := s.opt.Hidden(ctx, v.User)
		if err != nil {
			return err
		}
		for _, p := range hidden {
			delete(words, p)
		}
	}
	if len(words) == 0 {
		return nil
	}
	ids := make([]id.ID, 0, len(words))
	for p := range words {
		ids = append(ids, p)
	}
	slices.Sort(ids)
	group, _ := r.Group.Ref.ID()
	people, err := s.opt.Members(ctx, v, group, ids)
	for _, p := range people {
		r.People = append(r.People, Guest{p, words[p.ID]})
	}
	return err
}

// Draft is a room that a person opens. The zero values of the clock are 25 minutes of work and 5 minutes of break.
type Draft struct {
	Work    int    `json:"work,omitzero"`
	Rest    int    `json:"rest,omitzero"`
	Address string `json:"address,omitzero"` // of a call, for the ones who want to talk
}

func (d Draft) clean() (Draft, error) {
	if d.Work == 0 {
		d.Work = 25
	}
	if d.Rest == 0 {
		d.Rest = 5
	}
	switch {
	case d.Work < MinWork || d.Work > MaxWork:
		return d, errs.Field("work", "the work has %d to %d minutes", MinWork, MaxWork)
	case d.Rest < 1 || d.Rest > MaxRest:
		return d, errs.Field("rest", "the break has 1 to %d minutes", MaxRest)
	case d.Address == "":
		return d, nil
	}
	u, err := url.Parse(d.Address)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(d.Address) > MaxAddress {
		return d, errs.Field("address", "the address of a call begins with https:// and has at most %d characters", MaxAddress)
	}
	d.Address = u.String()
	return d, nil
}

// Start opens a room in a group. When one is open already, it returns that one, so two people who press the button at the same time are together. The viewer is in the room after Stay.
func (s *Service) Start(ctx context.Context, v access.Viewer, group id.ID, d Draft) (Room, error) {
	card, err := s.group(ctx, v, group)
	if err != nil {
		return Room{}, err
	}
	if d, err = d.clean(); err != nil {
		return Room{}, err
	}
	if s.opt.MayWrite != nil {
		if err := s.opt.MayWrite(ctx, v); err != nil {
			return Room{}, err
		}
	}
	if err := s.opt.Pace.Person(v.User, 1); err != nil {
		return Room{}, err
	}
	now := s.Now()
	var a row
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		list, err := tx.All[row]("SELECT "+columns+" FROM room_room WHERE grp = ? AND ended = 0", group)
		if err != nil {
			return err
		}
		for _, old := range list {
			end := old.end(now)
			if end.IsZero() {
				a = old
				return nil
			}
			if _, err := tx.Exec("UPDATE room_room SET ended = ? WHERE id = ?", end, old.ID); err != nil {
				return err
			}
		}
		a = row{ID: s.opt.IDs.Next(), Grp: group, Began: now, Seen: now, Work: d.Work, Rest: d.Rest, People: 1, Address: d.Address}
		if _, err := tx.Exec("INSERT INTO room_room ("+columns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", a.ID, a.Grp, a.Began, a.Ended, a.Seen, a.Work, a.Rest, a.People, a.Address); err != nil {
			return err
		}
		return live.Send(tx, live.Signal{Space: group, Kind: Kind})
	})
	if err != nil {
		return Room{}, err
	}
	out := a.show(card, now)
	return out, s.guests(ctx, v, &out, "")
}

// Stay says that the viewer is in a room and what they do there. An open page calls it again before live.Stay ends. A room that is over gives an error of the kind errs.Conflict.
func (s *Service) Stay(ctx context.Context, v access.Viewer, room id.ID, doing string) (Room, error) {
	if !slices.Contains(Doings(), doing) {
		return Room{}, errs.Field("doing", "a person in a study room has one of the words read, cards, exercises and notes")
	}
	a, card, err := s.find(ctx, v, room)
	if err != nil {
		return Room{}, err
	}
	now := s.Now()
	if !a.end(now).IsZero() {
		return Room{}, errOver
	}
	hub := s.opt.Live()
	there := hub.Visits(room)
	known := slices.Contains(there, live.Visit{Person: v.User, Word: doing})
	count := len(there)
	if !slices.ContainsFunc(there, func(x live.Visit) bool { return x.Person == v.User }) {
		count++
	}
	if err := hub.Enter(room, v.User, doing); err != nil {
		return Room{}, err
	}
	if now.Sub(a.Seen) >= fresh || count > a.People {
		if err := s.db.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.Exec("UPDATE room_room SET seen = ?, people = CASE WHEN people < ? THEN ? ELSE people END WHERE id = ? AND ended = 0", now, count, count, room)
			return err
		}); err != nil {
			return Room{}, err
		}
		a.Seen, a.People = now, max(a.People, count)
	}
	if !known {
		if err := hub.Say(live.Signal{Space: a.Grp, Kind: Kind}); err != nil {
			return Room{}, err
		}
	}
	out := a.show(card, now)
	return out, s.guests(ctx, v, &out, doing)
}

// Leave says that the viewer is not in a room any more. The last one who leaves closes it. It returns the room as it is then.
func (s *Service) Leave(ctx context.Context, v access.Viewer, room id.ID) (Room, error) {
	a, card, err := s.find(ctx, v, room)
	if err != nil {
		return Room{}, err
	}
	now, hub := s.Now(), s.opt.Live()
	there := hub.Visits(room)
	// A process that started a moment ago does not know who is there. It knows at least the one who leaves, or else the room stays open until Patience ends.
	last := len(there) == 1 && there[0].Person == v.User
	if err := hub.Quit(room, v.User); err != nil {
		return Room{}, err
	}
	if a.end(now).IsZero() {
		if err := s.db.Write(ctx, func(tx *db.Tx) error {
			if last {
				if _, err := tx.Exec("UPDATE room_room SET ended = ?, seen = ? WHERE id = ? AND ended = 0", now, now, room); err != nil {
					return err
				}
			}
			return live.Send(tx, live.Signal{Space: a.Grp, Kind: Kind})
		}); err != nil {
			return Room{}, err
		}
		if last {
			a.Ended, a.Seen = now, now
		}
	}
	out := a.show(card, now)
	if out.Ended.IsZero() {
		if err := s.guests(ctx, v, &out, ""); err != nil {
			return Room{}, err
		}
		out.People = slices.DeleteFunc(out.People, func(g Guest) bool { return g.Person.ID == v.User })
	}
	return out, nil
}

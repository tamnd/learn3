// Package meet has the meetings of groups: when and where a group comes together. A person can read the meetings of all their groups in the calendar program that they use.
//
// The package does not know groups. The program says for each viewer who can read the meetings of a channel and who can change them, each time.
package meet

import (
	"context"
	"embed"
	"io/fs"
	"net/url"
	"slices"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/pace"
	"github.com/tamnd/learn3/ref"
)

//go:embed migrations/*.sql
var files embed.FS

const (
	MaxTitle    = 120     // characters
	MaxPlace    = 500     // characters
	MaxNote     = 2000    // characters
	MaxMinutes  = 24 * 60 // of one meeting
	MaxWeeks    = 52      // meetings that a person makes together
	MaxUpcoming = 200     // meetings of one channel that are not over

	// MaxYears is how far away a meeting can be.
	MaxYears = 2

	pageSize = 50
)

// URL returns the page of a meeting.
func URL(meeting id.ID) string { return "/meetings/" + meeting.String() }

// Channel is a place in a group with meetings, as one viewer sees it.
type Channel struct {
	ID       id.ID
	Name     string
	Group    ref.Card
	Audience access.Audience // everybody who can read the meetings
	Rights   Rights
}

// Rights says what a viewer can do in a channel with meetings.
type Rights struct {
	Read bool
	Edit bool // make, change and delete meetings
	Come bool // see who comes, and say it. The members of the group can do it
}

// Meeting is one meeting of a group.
type Meeting struct {
	ID      id.ID     `json:"id"`
	Channel id.ID     `json:"channel"`
	Group   ref.Card  `json:"group"`
	Series  id.ID     `json:"series,omitzero"` // the same for all meetings that a person made together
	Title   string    `json:"title"`
	Starts  time.Time `json:"starts"`
	Ends    time.Time `json:"ends"`
	Zone    string    `json:"zone"`           // the time zone in which the group thinks about the hour
	Place   string    `json:"place,omitzero"` // words or a link
	Note    string    `json:"note,omitzero"`
	Version int       `json:"version"`
	Changed time.Time `json:"changed"`
	Edit    bool      `json:"edit"` // the viewer can change it
}

// URL returns the page of the meeting.
func (m Meeting) URL() string { return URL(m.ID) }

// Local returns the start in the time zone of the group.
func (m Meeting) Local() time.Time { return local(m.Starts, m.Zone) }

// Until returns the end in the time zone of the group.
func (m Meeting) Until() time.Time { return local(m.Ends, m.Zone) }

// Minutes returns how long the meeting is.
func (m Meeting) Minutes() int { return int(m.Ends.Sub(m.Starts) / time.Minute) }

// Link returns the place when it is a link, or nothing.
func (m Meeting) Link() string {
	u, err := url.Parse(m.Place)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return ""
	}
	return u.String()
}

func local(t time.Time, name string) time.Time {
	z, err := zone(name)
	if err != nil { // the server lost a zone that it had
		z = time.UTC
	}
	return t.In(z)
}

// zone finds a time zone. The name Local is the zone of the server, and no person means that.
func zone(name string) (*time.Location, error) {
	z, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" || len(name) > 64 {
		return nil, errs.Field("zone", "there is no time zone with this name")
	}
	return z, nil
}

// Clock is how a form writes a day and an hour, as "2027-03-01T19:00".
const Clock = "2006-01-02T15:04"

// At reads a day and an hour in a time zone.
func At(clock, name string) (time.Time, error) {
	z, err := zone(name)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.ParseInLocation(Clock, clock, z)
	if err != nil {
		return time.Time{}, errs.Field("starts", "write the day and the time as 2027-03-01T19:00")
	}
	return t, nil
}

// Options has what the service needs from the program.
type Options struct {
	// Channels returns a channel as the viewer sees it. The id is zero for a channel that has no meetings, or that the viewer cannot see. It is necessary.
	Channels func(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error)

	// Viewer returns a person with all their groups, for the calendar that a program reads without a sign-in. A person who does not exist gives errs.NotFound. It is necessary.
	Viewer func(ctx context.Context, person id.ID) (access.Viewer, error)

	// Members returns the ones of some people who are in a group now, in the order of their names. Without it, nobody sees who comes to a meeting.
	Members func(ctx context.Context, v access.Viewer, group ref.Ref, people []id.ID) ([]access.Person, error)

	// MayWrite returns an error for a person whom a moderator of the site stopped. Without it, everybody may write.
	MayWrite func(ctx context.Context, v access.Viewer) error

	// Pace is the speed of a person. Each change uses 1. The default is 30 in a minute, and 60 at once.
	Pace *pace.Limiter

	// IDs makes the ids. It is necessary.
	IDs *id.Source

	// Now is the clock. The default is time.Now.
	Now func() time.Time
}

// Service has all actions on meetings.
type Service struct {
	db  *db.DB
	opt Options
}

// New returns the service.
func New(d *db.DB, opt Options) (*Service, error) {
	if opt.Channels == nil || opt.Viewer == nil || opt.IDs == nil {
		return nil, errs.New(errs.Internal, "meet: the options need Channels, Viewer and IDs")
	}
	if opt.Pace == nil {
		opt.Pace = &pace.Limiter{PerMinute: 30, Burst: 60}
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Service{d, opt}, nil
}

// Name returns "meet".
func (s *Service) Name() string { return "meet" }

// Migrations returns the tables.
func (s *Service) Migrations() fs.FS { return files }

func (s *Service) now() time.Time { return s.opt.Now().UTC().Truncate(time.Millisecond) }

var (
	errSignIn    = errs.New(errs.SignIn, "sign in to see your meetings")
	errNoChannel = errs.New(errs.NotFound, "this channel does not exist, or you cannot see it")
	errGone      = errs.New(errs.NotFound, "this meeting does not exist, or you cannot see it")
	errRight     = errs.New(errs.Denied, "you cannot change the meetings of this channel")
	errMember    = errs.New(errs.Denied, "only the members of the group can say that they come")
	errOver      = errs.New(errs.Conflict, "this meeting is over")
	errOther     = errs.New(errs.Conflict, "this meeting changed in the meantime. Load the page again")
)

// row is a meeting in the database.
type row struct {
	ID      id.ID
	Channel id.ID
	access.Audience
	Series  id.ID
	Title   string
	Starts  time.Time
	Ends    time.Time
	Zone    string
	Place   string
	Note    string
	Version int
	Changed time.Time
}

const columns = "id, channel, aud, aud_id, series, title, starts, ends, zone, place, note, version, changed"

func (a row) show(c Channel) Meeting {
	return Meeting{a.ID, a.Channel, c.Group, a.Series, a.Title, a.Starts.UTC(), a.Ends.UTC(), a.Zone, a.Place, a.Note, a.Version, a.Changed.UTC(), c.Rights.Edit}
}

func (s *Service) rows(ctx context.Context, where string, args ...any) (list []row, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		list, err = tx.All[row]("SELECT "+columns+" FROM meet_meeting WHERE "+where, args...)
		return err
	})
	return list, err
}

// Channel returns a channel whose meetings the viewer can read.
func (s *Service) Channel(ctx context.Context, v access.Viewer, channel id.ID) (Channel, error) {
	if channel == 0 {
		return Channel{}, errNoChannel
	}
	c, err := s.opt.Channels(ctx, v, channel)
	if err == nil && (c.ID != channel || !c.Rights.Read) {
		err = errNoChannel
	}
	if err != nil {
		return Channel{}, err
	}
	return c, nil
}

// find returns a meeting that the viewer can read, with its channel.
func (s *Service) find(ctx context.Context, v access.Viewer, meeting id.ID) (row, Channel, error) {
	list, err := s.rows(ctx, "id = ?", meeting)
	if err != nil {
		return row{}, Channel{}, err
	}
	if len(list) == 0 {
		return row{}, Channel{}, errGone
	}
	c, err := s.Channel(ctx, v, list[0].Channel)
	if errs.KindOf(err) == errs.NotFound {
		err = errGone
	}
	return list[0], c, err
}

// Get returns a meeting that the viewer can read, with its channel.
func (s *Service) Get(ctx context.Context, v access.Viewer, meeting id.ID) (Meeting, Channel, error) {
	a, c, err := s.find(ctx, v, meeting)
	if err != nil {
		return Meeting{}, Channel{}, err
	}
	return a.show(c), c, nil
}

// Next returns the meetings of a channel that are not over, the first one first.
func (s *Service) Next(ctx context.Context, v access.Viewer, channel id.ID) (Channel, []Meeting, error) {
	c, err := s.Channel(ctx, v, channel)
	if err != nil {
		return c, nil, err
	}
	list, err := s.rows(ctx, "channel = ? AND ends > ? ORDER BY starts, id", channel, s.now())
	return c, all(list, c), err
}

// Past returns the meetings of a channel that are over, the last one first. Before is zero for the first part, and then it is the last meeting of the part before. More says that there are older ones.
func (s *Service) Past(ctx context.Context, v access.Viewer, channel, before id.ID) (c Channel, out []Meeting, more bool, err error) {
	if c, err = s.Channel(ctx, v, channel); err != nil {
		return c, nil, false, err
	}
	where, args := "channel = ? AND ends <= ?", []any{channel, s.now()}
	if before != 0 {
		last, err := s.rows(ctx, "id = ?", before)
		if err != nil || len(last) == 0 {
			return c, []Meeting{}, false, err
		}
		where, args = where+" AND (starts < ? OR starts = ? AND id < ?)", append(args, last[0].Starts, last[0].Starts, before)
	}
	list, err := s.rows(ctx, where+" ORDER BY starts DESC, id DESC LIMIT ?", append(args, pageSize+1)...)
	if more = len(list) > pageSize; more {
		list = list[:pageSize]
	}
	return c, all(list, c), more, err
}

func all(list []row, c Channel) []Meeting {
	out := make([]Meeting, len(list))
	for i, a := range list {
		out[i] = a.show(c)
	}
	return out
}

// Mine returns the next meetings in all groups of the viewer, at most 50. The first one is the first.
func (s *Service) Mine(ctx context.Context, v access.Viewer) ([]Meeting, error) {
	if !v.SignedIn() {
		return nil, errSignIn
	}
	return s.mine(ctx, v, s.now(), pageSize)
}

func (s *Service) mine(ctx context.Context, v access.Viewer, after time.Time, most int) ([]Meeting, error) {
	if len(v.Spaces) == 0 {
		return []Meeting{}, nil
	}
	list, err := s.rows(ctx, "aud = 1 AND aud_id {{in ids}} AND ends > ? ORDER BY starts, id LIMIT ?", db.List(v.Spaces), after, most)
	if err != nil {
		return nil, err
	}
	return s.readable(ctx, v, list)
}

// readable returns the meetings of a list that the viewer can read. The audience finds the meetings, and only the channel says who can read them.
func (s *Service) readable(ctx context.Context, v access.Viewer, list []row) (out []Meeting, err error) {
	out = []Meeting{}
	seen := map[id.ID]Channel{}
	for _, a := range list {
		c, known := seen[a.Channel]
		if !known {
			if c, err = s.Channel(ctx, v, a.Channel); err != nil && errs.KindOf(err) != errs.NotFound {
				return nil, err
			}
			seen[a.Channel] = c
		}
		if c.ID != 0 {
			out = append(out, a.show(c))
		}
	}
	return slices.Clip(out), nil
}

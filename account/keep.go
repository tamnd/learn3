package account

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/errs"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
)

// InviteLink lets new people make an account.
type InviteLink struct {
	Code string    `json:"code"`
	Uses int       `json:"uses"` // how many people can still use it
	Made time.Time `json:"made"`
	Ends time.Time `json:"ends"`
}

const (
	keepInvite = 14 * 24 * time.Hour
	inviteTime = 30 * 24 * time.Hour // the time that Options.Invites counts
	maxUses    = 100
)

// NewInvite makes an invite. A member makes invites for one person each, and the staff can make one for up to 100 people.
func (s *Service) NewInvite(ctx context.Context, person id.ID, uses int) (l InviteLink, err error) {
	if uses < 1 || uses > maxUses {
		return l, errs.Field("uses", "an invite is for 1 to %d people", maxUses)
	}
	now := s.now()
	l = InviteLink{Code: strings.ToLower(rand.Text()[:16]), Uses: uses, Made: now, Ends: now.Add(keepInvite)}
	return l, s.db.Write(ctx, func(tx *db.Tx) error {
		role, err := tx.One[Role]("SELECT role FROM account_user WHERE id = ?", person)
		if err != nil {
			return err
		}
		if !role.staff() {
			l.Uses = 1
			n, err := tx.One[int]("SELECT COUNT(*) FROM account_invite WHERE author = ? AND made > ?", person, now.Add(-inviteTime))
			if err != nil {
				return err
			}
			if n >= s.opt.Invites {
				return errs.New(errs.TooMany, "you can make %d invites in 30 days", s.opt.Invites)
			}
		}
		_, err = tx.Exec("INSERT INTO account_invite (code, author, uses, made, ends) VALUES (?, ?, ?, ?, ?)", l.Code, person, l.Uses, l.Made, l.Ends)
		return err
	})
}

// Invites returns the invites of a person that somebody can still use.
func (s *Service) Invites(ctx context.Context, person id.ID) (list []InviteLink, err error) {
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		list, err = tx.All[InviteLink]("SELECT code, uses, made, ends FROM account_invite WHERE author = ? AND uses > 0 AND ends > ? ORDER BY made DESC, code", person, s.now())
		return err
	})
	return list, err
}

// EndInvite makes an invite useless. It still counts for the limit.
func (s *Service) EndInvite(ctx context.Context, person id.ID, code string) error {
	return s.exec(ctx, "UPDATE account_invite SET uses = 0 WHERE author = ? AND code = ?", person, code)
}

func (s *Service) useInvite(tx *db.Tx, code string) error {
	n, err := tx.Exec("UPDATE account_invite SET uses = uses - 1 WHERE code = ? AND uses > 0 AND ends > ?", strings.ToLower(strings.TrimSpace(code)), s.now())
	if err == nil && n == 0 {
		return errs.Field("invite", "this invite is used or too old. Ask for a new one")
	}
	return err
}

// wait is how long a person can come back after they left.
const wait = 14 * 24 * time.Hour

// Leave hides an account and ends its sessions and tokens. After 14 days the job deletes all data of the person. A sign-in before that brings the account back.
func (s *Service) Leave(ctx context.Context, person id.ID, password string, dev Device) (until time.Time, err error) {
	if _, err := s.check(ctx, person, password, dev); err != nil {
		return until, err
	}
	until = s.now().Add(wait)
	return until, s.db.Write(ctx, func(tx *db.Tx) error {
		n, err := tx.Exec("UPDATE account_user SET leaves = ? WHERE id = ? AND leaves = 0", until, person)
		if err != nil || n == 0 {
			return err
		}
		if err := signOutAll(tx, person); err != nil {
			return err
		}
		return s.event(tx, "account.left", person, person)
	})
}

// Jobs returns the work of each night, which deletes the people who left, and old sessions, invites and user names. With Options.Page there is also the look at the links of people.
func (s *Service) Jobs() []job.Job {
	list := []job.Job{{Name: "account.clean", When: job.Daily(3, 40), Run: s.clean}}
	if s.opt.Page != nil && s.opt.URL != "" {
		list = append(list, job.Job{Name: "account.prove", When: job.Every(time.Minute), Run: s.Prove})
	}
	return list
}

func (s *Service) clean(ctx context.Context) error {
	now := s.now()
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		for _, q := range []struct {
			sql string
			at  time.Time
		}{
			{"DELETE FROM account_session WHERE seen < ?", now.Add(-keepSession)},
			{"DELETE FROM account_token WHERE ends < ?", now},
			{"DELETE FROM account_invite WHERE made < ?", now.Add(-inviteTime)},
			{"DELETE FROM account_handle WHERE until < ?", now},
			{"DELETE FROM account_link WHERE ends < ?", now.Add(-linkMemory)},
		} {
			if _, err := tx.Exec(q.sql, q.at); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || s.opt.Erase == nil {
		return err
	}
	var gone []id.ID
	err = s.db.Read(ctx, func(tx *db.Tx) (err error) {
		gone, err = tx.All[id.ID]("SELECT id FROM account_user WHERE leaves > 0 AND leaves <= ? ORDER BY leaves LIMIT 1000", now)
		return err
	})
	if err != nil {
		return err
	}
	for _, person := range gone {
		if err := s.opt.Erase(ctx, person); err != nil {
			return err
		}
	}
	return nil
}

// Export writes the profile and the lists of a person.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	type tieRow struct {
		Handle string    `json:"handle"`
		At     time.Time `json:"at"`
	}
	type profile struct {
		ID       id.ID     `json:"id"`
		Handle   string    `json:"handle"`
		Mail     string    `json:"mail,omitzero" db:"-"`
		Name     string    `json:"name"`
		Bio      string    `json:"bio"`
		Picture  string    `json:"picture,omitzero"` // the name of the file in the folder of the pictures
		Lang     string    `json:"lang"`
		Zone     string    `json:"zone,omitzero"`
		Approves bool      `json:"approves"`
		Made     time.Time `json:"made"`
		Mastodon string    `json:"mastodon,omitzero"`
	}
	var out struct {
		Profile   profile      `json:"profile"`
		Following []tieRow     `json:"following"`
		Followers []tieRow     `json:"followers"`
		Muted     []tieRow     `json:"muted"`
		Blocked   []tieRow     `json:"blocked"`
		Sessions  []Session    `json:"sessions"`
		Tokens    []Token      `json:"tokens"`
		Keys      []Key        `json:"passkeys"`
		Invites   []InviteLink `json:"invites"`
		Links     []Place      `json:"links"`
	}
	err := s.db.Read(ctx, func(tx *db.Tx) (err error) {
		if out.Profile, err = tx.One[profile]("SELECT id, handle, name, bio, picture, lang, zone, approves, made, mastodon FROM account_user WHERE id = ?", person); err != nil {
			return err
		}
		if out.Profile.Mail, err = addressOf(tx, person); err != nil {
			return err
		}
		for side, dest := range map[Side]*[]tieRow{Follows: &out.Following, Followers: &out.Followers, Muted: &out.Muted, Blocked: &out.Blocked} {
			if *dest, err = tx.All[tieRow]("SELECT u.handle, t.at FROM account_user u JOIN "+sides[side]+" ORDER BY t.at, u.id", person); err != nil {
				return err
			}
		}
		if out.Sessions, err = tx.All[Session]("SELECT id, device, made, seen FROM account_session WHERE person = ? ORDER BY id", person); err != nil {
			return err
		}
		if out.Tokens, err = tokens(tx, person); err != nil {
			return err
		}
		if out.Keys, err = keys(tx, person); err != nil {
			return err
		}
		if out.Links, err = places(tx, person); err != nil {
			return err
		}
		out.Invites, err = tx.All[InviteLink]("SELECT code, uses, made, ends FROM account_invite WHERE author = ? ORDER BY made, code", person)
		return err
	})
	if err != nil {
		return err
	}
	return f.JSON("account.json", out)
}

// Erase deletes a person. The user name stays closed for a year, so that nobody can take the place of the person. It is stored as a hash, without the person.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	names, err := tx.All[string]("SELECT handle FROM account_user WHERE id = ? UNION SELECT handle FROM account_handle WHERE person = ? AND until > ?", person, person, s.now())
	if err != nil {
		return err
	}
	for _, q := range []string{
		"DELETE FROM account_user WHERE id = ?",
		"DELETE FROM account_handle WHERE person = ?",
		"DELETE FROM account_place WHERE person = ?",
		"DELETE FROM account_session WHERE person = ?",
		"DELETE FROM account_token WHERE person = ?",
		"DELETE FROM account_key WHERE person = ?",
		"DELETE FROM account_challenge WHERE person = ?",
		"DELETE FROM account_mail WHERE person = ?",
		"DELETE FROM account_link WHERE person = ?",
		"DELETE FROM account_invite WHERE author = ?",
		"DELETE FROM account_follow WHERE follower = ?",
		"DELETE FROM account_follow WHERE person = ?",
		"DELETE FROM account_block WHERE author = ?",
		"DELETE FROM account_block WHERE person = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	for _, h := range names {
		if _, err := tx.Exec("INSERT INTO account_handle (handle, person, until) VALUES (?, 0, ?) ON CONFLICT (handle) DO UPDATE SET until = excluded.until", hiddenHandle(h), s.now().Add(keepHandle)); err != nil {
			return err
		}
	}
	return nil
}

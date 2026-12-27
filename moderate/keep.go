package moderate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/job"
)

// Quarter has the totals of three months. It is public, so it names nobody.
type Quarter struct {
	Quarter string         `json:"quarter"` // as "2027-Q1"
	Reports map[Reason]int `json:"reports"`
	Filter  int            `json:"filter"` // texts that the filter found
	Actions map[Kind]int   `json:"actions"`
	Appeals int            `json:"appeals"`
	Agreed  int            `json:"agreed"` // appeals where the moderators were wrong
}

func quarter(t time.Time) string {
	return fmt.Sprintf("%d-Q%d", t.UTC().Year(), (int(t.UTC().Month())+2)/3)
}

// count adds one to a total. The totals stay when the records go.
func (s *Service) count(tx *db.Tx, what string) error {
	_, err := tx.Exec("INSERT INTO moderate_total (quarter, what, n) VALUES (?, ?, 1) ON CONFLICT (quarter, what) DO UPDATE SET n = moderate_total.n + 1", quarter(s.now()), what)
	return err
}

// Totals returns the numbers of the last quarters, the newest first.
func (s *Service) Totals(ctx context.Context) ([]Quarter, error) {
	type total struct {
		Quarter string
		What    string
		N       int
	}
	list := []Quarter{}
	err := s.db.Read(ctx, func(tx *db.Tx) error {
		for t, err := range tx.Rows[total]("SELECT quarter, what, n FROM moderate_total ORDER BY quarter DESC, what LIMIT 400") {
			if err != nil {
				return err
			}
			if len(list) == 0 || list[len(list)-1].Quarter != t.Quarter {
				list = append(list, Quarter{Quarter: t.Quarter, Reports: map[Reason]int{}, Actions: map[Kind]int{}})
			}
			q := &list[len(list)-1]
			switch r, ok := strings.CutPrefix(t.What, "report:"); {
			case ok:
				q.Reports[Reason(r)] = t.N
			case t.What == "filter":
				q.Filter = t.N
			case t.What == "appeal":
				q.Appeals = t.N
			case t.What == "agreed":
				q.Agreed = t.N
			default:
				q.Actions[Kind(t.What)] = t.N
			}
		}
		return nil
	})
	return list, err
}

// Jobs returns the job that deletes old records, and the memory of the filter.
func (s *Service) Jobs() []job.Job {
	return []job.Job{{Name: "moderate.clean", When: job.Daily(3, 50), Run: s.clean}}
}

// clean deletes the cases that ended more than a year ago, with everything in them.
func (s *Service) clean(ctx context.Context) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		end := s.now().AddDate(-1, 0, 0)
		for _, table := range []string{"moderate_report", "moderate_action", "moderate_appeal"} {
			if _, err := tx.Exec("DELETE FROM "+table+" WHERE case_id IN (SELECT id FROM moderate_case WHERE closed > 0 AND closed < ?)", end); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("DELETE FROM moderate_case WHERE closed > 0 AND closed < ?", end); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM moderate_text WHERE at < ?", s.now().Add(-oneDay))
		return err
	})
}

// Export writes the reports of a person, and what the moderators wrote to them.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	const all = 1 << 30
	sent, err := s.sent(ctx, person, all)
	if err != nil {
		return err
	}
	told, err := s.told(ctx, person, all)
	if err != nil {
		return err
	}
	return f.JSON("moderation.json", struct {
		Reports []Sent `json:"reports"`
		Actions []Told `json:"actions"`
	}{sent, told})
}

// Erase deletes all texts by a person and about them. The rest of a record stays until the job deletes it, with the id only.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{
		"UPDATE moderate_case SET title = '', body = '' WHERE author = ?",
		"UPDATE moderate_report SET note = '' WHERE person = ?",
		"UPDATE moderate_action SET reason = '' WHERE person = ?",
		"DELETE FROM moderate_appeal WHERE person = ?",
		"DELETE FROM moderate_person WHERE person = ?",
		"DELETE FROM moderate_text WHERE author = ?",
		"UPDATE moderate_site SET moderator = 0 WHERE moderator = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

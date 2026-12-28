package notify

import (
	"context"
	"time"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/archive"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/id"
	"github.com/tamnd/learn3/ref"
)

// Export writes the notifications, the devices and the settings of a person.
func (s *Service) Export(ctx context.Context, person id.ID, f *archive.Folder) error {
	x, err := s.Settings(ctx, access.Viewer{User: person})
	if err != nil {
		return err
	}
	type item struct {
		What   What      `json:"what"`
		More   string    `json:"more,omitzero"`
		About  ref.Ref   `json:"about,omitzero"`
		Object ref.Ref   `json:"object,omitzero"`
		At     time.Time `json:"at"`
		Seen   bool      `json:"seen"`
	}
	items := []item{}
	err = s.db.Read(ctx, func(tx *db.Tx) error {
		for r, err := range tx.Rows[row](columns+"WHERE person = ? ORDER BY id", person) {
			if err != nil {
				return err
			}
			items = append(items, item{r.What, r.More, r.About, r.Object, r.At, r.Seen})
		}
		return nil
	})
	if err != nil {
		return err
	}
	devices, err := s.Devices(ctx, access.Viewer{User: person})
	if err != nil {
		return err
	}
	return f.JSON("notifications.json", struct {
		Settings Settings `json:"settings"`
		Devices  []Device `json:"devices"`
		Items    []item   `json:"items"`
	}{x, devices, items})
}

// Erase deletes the notifications, the devices and the settings of a person, and the lines of others about what the person did.
func (s *Service) Erase(tx *db.Tx, person id.ID) error {
	for _, q := range []string{
		"DELETE FROM notify_item WHERE person = ?",
		"DELETE FROM notify_item WHERE actor = ?",
		"DELETE FROM notify_channel WHERE person = ?",
		"DELETE FROM notify_device WHERE person = ?",
		"DELETE FROM notify_person WHERE person = ?",
	} {
		if _, err := tx.Exec(q, person); err != nil {
			return err
		}
	}
	return nil
}

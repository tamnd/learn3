package full_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

// A person who knows a concept sees the open questions about it, and can get one of them each day.
func TestQuestionsForYou(t *testing.T) {
	withDB(t, full.Options{NoLimits: true}, func(t *testing.T, d *db.DB, site *full.Site, url string) {
		install(t, site)
		kim, lan := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan")
		kim.Open("/threads/new?about=exercise:math/exr:three-lines").Press("Ask", "title", "How do they meet?").Is(200)
		kim.Open("/threads/new").Press("Ask", "title", "What has no end?", "text", "Is it a [[straight-line]]?").Is(200)
		kim.Open("/threads/new").Press("Ask", "title", "Is it flat?", "text", "The [[plane]]").Is(200)
		hears(t, site)
		lan.Open("/questions").Is(200).Click("For you").Is(200).Sees("There is no open question for you now").Misses("How do they meet?")

		// Two right exercises on two days show that Lan knows the concept.
		me, err := site.Accounts.Find(t.Context(), "lan")
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Write(t.Context(), func(tx *db.Tx) error {
			for i, at := range []time.Time{time.Now().Add(-72 * time.Hour), time.Now().Add(-24 * time.Hour)} {
				if _, err := tx.Exec("INSERT INTO progress_evidence (id, person, concept, kind, source, about, score, weight, at) VALUES (?, ?, 'concept:math/line', 'exercise', ?, ?, 1.0, 1.0, ?)", i+1, me, []string{"attempt:1", "attempt:2"}[i], []string{"exercise:math/exr:meet", "exercise:math/exr:three-lines"}[i], at.UnixMilli()); err != nil {
					return err
				}
			}
			_, err := tx.Exec("INSERT INTO job (name, next, until, last, tries, error) VALUES ('notify.offer', 0, 0, 0, 0, '')")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		lan.Open("/questions/near").Sees("How do they meet?", "What has no end?").Misses("Is it flat?")
		uitest.NewBrowser(t, url).Open("/questions").Misses("For you").Open("/questions/near").Sees("Password")

		// The wish for a question a day is in the settings of the notifications.
		lan.Click("Get one a day").Is(200).Sees("A question for you").Press("Save", "page", "questions").Is(200).Sees("Your settings are saved.")
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		ended := make(chan error, 1)
		go func() { ended <- site.App.Jobs().Run(ctx) }()
		for !strings.Contains(lan.Open("/notifications").Is(200).Text, "How do they meet?") && ctx.Err() == nil {
			time.Sleep(20 * time.Millisecond)
		}
		stop()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
		lan.ClickOn("How do they meet?").Is(200).Sees("Kim")
		kim.Open("/notifications/settings").Sees("A question for you")
	})
}

// A site without the progress does not know what a person can answer.
func TestNoQuestionsForYou(t *testing.T) {
	with(t, full.Options{NoLimits: true, Features: []string{"account", "discuss", "notify"}}, func(t *testing.T, site *full.Site, url string) {
		kim := enter(t, site, url, "kim", "Kim")
		kim.Open("/questions").Is(200).Misses("For you")
		kim.Open("/questions/near").Is(404)
		kim.Open("/notifications/settings").Is(200).Misses("A question for you")
	})
}

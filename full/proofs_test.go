package full_test

import (
	"strings"
	"testing"

	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/ui/uitest"
)

const myProof = "The second equation gives a value for $y$.\n\nPut it in the *first* one.\n\nSo the point is $(3, 1)$."

// A person gives a proof to other people. They write remarks on its steps, and the verdict counts for what the person can do.
func TestProofs(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		heard := func() { // the verdict comes to the progress through the events
			t.Helper()
			if err := site.App.Bus().Drain(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		kim, lan, minh, visitor := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh"), uitest.NewBrowser(t, url)
		const exercise = "/math/item/exr:meet"
		visitor.Open("/questions/proofs").Is(200).Sees("No proof waits for a check here.")
		visitor.Open("/questions/proofs/new?attempt=0").Sees("Sign in")
		kim.Open("/questions/proofs/new").Is(404)
		kim.Open("/questions/proofs/new?attempt=nothing").Is(404)

		// The link comes with the end of the work.
		kim.Open(exercise).Press("Compare with the solution", "text", myProof).Is(200).Misses("Ask other people to check it")
		kim.Press("Right in part").Is(200).Click("Ask other people to check it").Is(200).Sees("Find the point", "Put it in the first one.", "Each paragraph is a step")
		form := kim.URL
		lan.Open(strings.TrimPrefix(form, url)).Is(404)
		kim.Press("Give it to the readers", "tried", "Is the *second* step right?").Is(200).Sees("Your proof is here. Now it waits for a reader.", "Proof of Find the point", "waits for a check", "The author asks", "Is the second step right?", "Nobody checked this version yet.").Misses("This proof gives the solution away", "Check this proof")
		proof, _, _ := strings.Cut(strings.TrimPrefix(kim.URL, url), "?")
		kim.Open(strings.TrimPrefix(form, url)).Is(200).Sees("Proof of Find the point")
		kim.Open(exercise).Misses("Ask other people to check it").Click("Your proof and its checks").Is(200).Sees("Proof of Find the point")

		// A reader finds it. The proof is closed for a person who did not finish the exercise.
		visitor.Open("/questions").Misses("Proof of Find the point").Click("Proofs").Is(200).Sees("Proof of Find the point", "Kim").Misses("Put it in the").Click("Proof of Find the point waits for a check · Kim · now").Is(200).Sees("This proof gives the solution away. Show it").Misses("Check this proof")
		visitor.Open(proof + "/check").Sees("Sign in")
		kim.Open(proof + "/check").Is(403)
		lan.Open(exercise).Press("I did it on paper").Press("Right").Is(200).Misses("Ask other people to check it").Click("Proofs of other people that need a check").Is(200).Sees("Proof of Find the point")

		lan.Open(proof).Is(200).Misses("This proof gives the solution away").Click("Check this proof").Is(200).Sees("Your verdict", "The author asks", "Put it in the first one.")
		lan.Press("Send the check", "verdict", "wrong").Is(422)
		lan.Press("Send the check", "r2", "Which value do you *put* there?", "verdict", "").Is(422)
		if got := lan.Value("r2"); got != "Which value do you *put* there?" {
			t.Errorf("the remark in the form is %q", got)
		}
		lan.Press("Send the check", "verdict", "wrong").Is(200).Sees("Your check is here.", "found an error", "not correct yet", "Which value do you put there?", "Remarks on steps 2", "Edit your check").Misses("Nobody checked this version yet.", "confirmed")

		// The author agrees, and the check counts for the reader.
		heard()
		lan.Open("/math/concepts/determinant").Misses("you checked a proof")
		kim.Open(proof).Press("I agree").Is(200).Sees("You agree with this check.", "confirmed")
		visitor.Open(proof).Sees("the author agrees", "confirmed")
		heard()
		lan.Open("/math/concepts/determinant").Sees("Find the point", "you checked a proof, and others agree with you")
		kim.Open("/math/concepts/determinant").Misses("other people found your proof right")
		visitor.Open("/questions/proofs").Misses("Proof of Find the point").Click("Show the checked proofs too").Sees("Proof of Find the point", "not correct yet").Click("Only the proofs that need a check").Misses("Proof of Find the point")

		// A new text needs a new check. A reader with the old text in the form hears about it.
		minh.Open(proof + "/check").Is(200)
		two := enterAgain(t, url, "kim")
		two.Open(proof + "/edit").Is(200).Sees("Edit the proof")
		kim.Open(proof).Click("Edit").Press("Save", "text", "The second equation gives $y = 1$.\n\nThen the first one gives $x = 3$.").Is(200).Sees("waits for a check", "Nobody checked this version yet.", "Checks of an older version", "Step 2", "Which value do you put there?")
		two.Press("Save", "text", "Another text.").Is(409).Sees("The text now", "Then the first one gives")
		minh.Press("Send the check", "r1", "Good.", "r3", "Say why.", "text", "Almost.", "verdict", "gap").Is(409).Sees("Then the first one gives")
		if a, b := minh.Value("r1"), minh.Value("text"); a != "Good." || b != "Almost.\n\n3: Say why." {
			t.Errorf("after the conflict the form has %q and %q", a, b)
		}
		minh.Press("Send the check", "text", "Almost.").Is(200).Sees("found a gap", "correct with a small gap")
		heard()
		kim.Open("/math/concepts/determinant").Sees("other people found your proof right, with a small gap")
		lan.Open(proof).Click("Check the new version").Is(200).Sees("Your last check", "Which value do you put there?").Press("Send the check", "verdict", "correct").Is(200).Sees("says it is correct", "found a gap", "confirmed")
		visitor.Open(proof+"/history").Is(200).Sees("Put it in the first one.", "Then the first one gives")

		// Other texts below the proof.
		lan.Open(proof).Press("Comment", "text", "A picture helps here.").Is(200).Sees("A picture helps here.")
		kim.Open(proof).ClickIn("Almost.", "Reply").Is(200).Press("Reply", "text", "What is missing?").Is(200).Sees("What is missing?")
		minh.Open(proof).Click("Edit your check").Is(200).Press("Save", "text", "The reason is missing.").Is(200).Sees("The reason is missing.", "found a gap").Misses("Almost.")

		visitor.Press("Use", "lang", "vi").Open(proof).Is(200).Sees("The reason is missing.").Misses("Checks of an older version", "found a gap")

		kim.Open(proof).Click("Delete").Is(200).Press("Delete").Is(200)
		visitor.Open("/questions/proofs?all=1").Misses("Find the point")
		heard()
		kim.Open("/math/concepts/determinant").Misses("other people found your proof right")
		kim.Open(exercise).Sees("Ask other people to check it")
	})
}

// A person who looked at the solution first has no proof to give. A moderator can hide a check, and then it does not count.
func TestProofReport(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		install(t, site)
		kim, lan, minh := enter(t, site, url, "kim", "Kim"), enter(t, site, url, "lan", "Lan"), enter(t, site, url, "minh", "Minh")
		lan.Open("/math/item/exr:meet").Press("Show me the solution").Is(200).Misses("Ask other people to check it")
		minh.Open("/math/item/exr:meet").Press("Compare with the solution", "text", myProof).Press("Right").Click("Ask other people to check it").Press("Give it to the readers").Is(200)
		proof, _, _ := strings.Cut(strings.TrimPrefix(minh.URL, url), "?")
		lan.Open(proof).Click("Check this proof").Press("Send the check", "text", "Buy my watches.", "verdict", "wrong").Is(200)
		minh.Open(proof).Sees("not correct yet").ClickIn("Buy my", "Report").Is(200).Press("Send", "reason", "spam").Is(200)
		kim.Open("/moderation/queue").Click("Find the point").Is(200).Sees("Buy my watches.", "found an error").Press("Save", "kind", "hide", "reason", "This is an advertisement.").Is(200)
		minh.Open(proof).Is(200).Sees("waits for a check").Misses("Buy my watches.", "not correct yet")
	})
}

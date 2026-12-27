package full_test

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3/account"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/full"
	"github.com/tamnd/learn3/httpx"
	"github.com/tamnd/learn3/ui/uitest"
)

const secret = "a long secret of nobody"

// each runs the full site on each database.
func each(t *testing.T, fn func(t *testing.T, site *full.Site, url string)) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		site, err := full.New(full.Options{DB: d, Log: slog.New(slog.DiscardHandler), Name: "Test site", Insecure: true, Limit: &httpx.Limiter{PerMinute: 1e6, Burst: 1e6}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := site.App.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := site.Accounts.Add(t.Context(), "kim", "Kim", secret, account.Owner); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(site.App.Handler())
		t.Cleanup(srv.Close)
		fn(t, site, srv.URL)
	})
}

func TestWords(t *testing.T) { uitest.Words(t, "pages") }

// Two people do here all that a person can do with an account, each in one browser and without JavaScript.
func TestTwoPeople(t *testing.T) {
	each(t, func(t *testing.T, _ *full.Site, url string) {
		kim, lan := uitest.NewBrowser(t, url), uitest.NewBrowser(t, url)

		// A page for members sends a visitor to the sign-in and back.
		kim.Open("/settings/invites").Is(200).Sees("Password")
		kim.Press("Sign in", "handle", "@kim", "password", "wrong wrong wrong").Is(401)
		if kim.Value("handle") != "@kim" {
			t.Error("the form lost the user name")
		}
		kim.Press("Sign in", "password", secret).Is(200).Sees("You have no open invites.")
		kim.Press("Make an invite", "uses", "0").Is(422)
		kim.Press("Make an invite", "uses", "1").Is(200).Sees("The invite is ready", "1 person can still use it.")
		invite := kim.Copy("copy")

		lan.Open(invite).Is(200)
		lan.Press("Make an account", "handle", "lan", "name", "Lan", "password", "short", "year", "1990").Is(422)
		if lan.Value("invite") == "" || lan.Value("name") != "Lan" {
			t.Error("the form lost its fields")
		}
		lan.Press("Make an account", "password", secret).Is(200).Sees("Your page")
		uitest.NewBrowser(t, url).Open(invite).Press("Make an account", "handle", "bot", "name", "B", "password", secret, "year", "1990").Is(422)

		lan.Open("/settings").Press("Save", "bio", "I learn **groups**.\r\n\r\nNow $x^2$ and @kim.", "approves", "on").Is(200).Sees("Your profile is saved.")
		if got := lan.Value("bio"); got != "I learn **groups**.\n\nNow $x^2$ and @kim." {
			t.Errorf("the bio is %q", got)
		}

		kim.Open("/@Lan").Is(200).Sees("I learn groups.", "@lan")
		if !strings.HasSuffix(kim.URL, "/@lan") {
			t.Errorf("the page is at %s", kim.URL)
		}
		kim.Press("Ask to follow").Sees("Take the request back")
		lan.Open("/settings/people").Click("Waiting for you 1").Sees("Kim")
		lan.PressIn("Kim", "Accept").Sees("There is nobody in this list.")
		kim.Open("/@lan").Sees("Unfollow")
		lan.Open("/@kim").Sees("follows you", "staff").Press("Follow").Sees("Unfollow")
		kim.Open("/settings/people").Sees("You follow 1", "Followers 1").PressIn("Lan", "Unfollow").Sees("You follow 0")

		// The end of a mute is not the end of a block, and a block hides both.
		lan.Open("/@kim").Press("Mute").Press("End the mute").Press("Block").Sees("You do not see each other.")
		kim.Open("/@lan").Is(404)
		lan.Open("/settings/people?list=blocked").PressIn("Kim", "End the block").Sees("There is nobody in this list.")
		kim.Open("/@lan").Is(200)

		kim.Open("/settings/tokens").Press("Make a token", "name", "nightly").Is(422)
		kim.Press("Make a token", "scope", "people:read").Is(200).Sees("This is the new token")
		if n := len(kim.Copy("copy")); n < 20 {
			t.Errorf("the token has %d characters", n)
		}
		kim.Open("/settings/tokens").Misses("This is the new token").PressIn("nightly", "End").Sees("does not work any more").Misses("nightly")

		// The second browser of Lan ends when the password changes in the first.
		phone := uitest.NewBrowser(t, url)
		phone.Open("/signin").Press("Sign in", "handle", "lan", "password", secret).Is(200)
		lan.Open("/settings/security").Sees("Firefox", "this one")
		lan.Press("Change the password", "old", "no", "password", "another long secret").Is(422)
		lan.Press("Change the password", "old", secret, "password", "another long secret").Sees("The password is new")
		phone.Open("/settings").Sees("Password")

		lan.Open("/settings/leave").Press("Leave", "password", secret).Is(422)
		lan.Press("Leave", "password", "another long secret").Is(200).Sees("You left")
		lan.Open("/").Sees("Sign in")
		kim.Open("/@lan").Is(404)
		lan.Open("/signin").Press("Sign in", "handle", "lan", "password", "another long secret").Is(200)
		kim.Open("/@lan").Is(200)

		kim.Press("Sign out").Sees("Sign in")
		kim.Open("/settings").Sees("Password")
	})
}

func TestVietnamese(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, url string) {
		b := uitest.NewBrowser(t, url)
		b.Open("/signup").Press("Use", "lang", "vi", "theme", "dark").Is(200).Misses("Make an account", "Password")
		b.Open("/signin").Press("Đăng nhập", "handle", "kim", "password", secret).Is(200)

		// The account keeps the language, so another browser has it after the sign-in.
		b.Press("Dùng", "lang", "vi")
		other := uitest.NewBrowser(t, url)
		other.Open("/signin").Press("Sign in", "handle", "kim", "password", secret).Is(200).Misses("Your page")
		for _, page := range []string{"/", "/@kim", "/settings", "/settings/people", "/settings/security", "/settings/invites", "/settings/tokens", "/settings/leave", "/nothing", "/no/thing"} {
			other.Open(page).Misses("the ", "Settings")
		}
	})
}

func TestExportOfTheSite(t *testing.T) {
	each(t, func(t *testing.T, site *full.Site, _ string) {
		if _, err := site.App.OpenAPI(); err != nil {
			t.Error(err)
		}
		if len(site.App.Scopes()) == 0 {
			t.Error("a token can do nothing")
		}
	})
}

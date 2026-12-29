package main

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tamnd/learn3/access"
	"github.com/tamnd/learn3/db"
	"github.com/tamnd/learn3/db/dbtest"
	"github.com/tamnd/learn3/ui/uitest"
)

func TestNotes(t *testing.T) {
	dbtest.Each(t, func(t *testing.T, d *db.DB) {
		s, err := open(t.Context(), d, newPeople(access.Person{ID: 1, Handle: "kim", Name: "Kim"}, access.Person{ID: 2, Handle: "lan", Name: "Lan"}))
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(s.handler())
		t.Cleanup(srv.Close)
		kim, lan := uitest.NewBrowser(t, srv.URL), uitest.NewBrowser(t, srv.URL)

		if kim.Open("/notes"); !strings.HasPrefix(kim.URL, srv.URL+"/signin") {
			t.Errorf("a visitor who opens the notes is at %s", kim.URL)
		}
		kim.Press("Kim").Sees("Hello Kim")
		kim.Click("Write a note").Press("Done", "title", "Rank", "text", "The rank is at most $n$.").Is(http.StatusOK).Sees("Rank", "The rank is at most")
		page := strings.TrimPrefix(kim.URL, srv.URL)
		kim.Open("/").Sees("Rank").Click("Rank").Sees("The rank is at most")
		kim.Click("Profile").Is(http.StatusOK).Sees("Kim")

		lan.Open("/signin").Press("Lan").Sees("Hello Lan").Misses("Rank")
		lan.Open(page).Is(http.StatusNotFound)
		kim.Open(page + "/share").Press("Make a link")
		lan.Open(strings.TrimPrefix(kim.Copy("new-link"), "http://"+address)).Sees("Kim", "The rank is at most")

		var file bytes.Buffer
		if err := s.app.Export(t.Context(), 1, &file); err != nil {
			t.Fatal(err)
		}
		if _, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len())); err != nil {
			t.Error(err)
		}
		if err := s.app.Erase(t.Context(), 1); err != nil {
			t.Fatal(err)
		}
		kim.Open("/").Sees("Hello Kim").Misses("Rank")
		kim.Press("Sign out").Sees("Sign in").Misses("Hello")
	})
}

package ref

import (
	"encoding/json/v2"
	"testing"
)

func TestParse(t *testing.T) {
	for _, s := range []string{"stmt:math/thm:rank-nullity", "volume:math/A1", "post:01k3v9q2m7xa4", "tag:đại-số"} {
		r, err := Parse(s)
		if err != nil || r.String() != s {
			t.Errorf("Parse(%q) = %q, %v", s, r, err)
		}
	}
	for _, s := range []string{"", "stmt", "stmt:", ":x", "Stmt:x", "stmt:a b", "stmt:a\nb", `post:<b>`, "post:\xff"} {
		if r, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %q with no error", s, r)
		}
	}
}

func TestSubject(t *testing.T) {
	r := Ref{Statement, "math/thm:rank-nullity"}
	if r.Subject() != "math" {
		t.Errorf("Subject = %q", r.Subject())
	}
	if s := (Ref{Post, "01k3v9q2m7xa4"}).Subject(); s != "" {
		t.Errorf("the subject of a post is %q", s)
	}
}

func TestHeading(t *testing.T) {
	for title, want := range map[string]string{"linear map": "Linear map", "định thức": "Định thức", "p-adic number": "p-adic number", "SVD": "SVD", "": ""} {
		if got := (Card{Ref: Ref{Concept, "math/x"}, Title: title}).Heading(); got != want {
			t.Errorf("the heading of %q is %q", title, got)
		}
	}
	if got := (Card{Ref: Ref{User, "x"}, Title: "kim"}).Heading(); got != "kim" {
		t.Errorf("the heading of a person is %q", got)
	}
}

func TestScanAndJSON(t *testing.T) {
	want := Ref{Exercise, "math/exr:rank-of-sum"}
	v, _ := want.Value()
	var got Ref
	if err := got.Scan(v); err != nil || got != want {
		t.Errorf("Scan = %v, %v", got, err)
	}
	if err := got.Scan(nil); err != nil || !got.IsZero() {
		t.Errorf("Scan(nil) = %v, %v", got, err)
	}
	b, err := json.Marshal(map[Ref]int{want: 1})
	if err != nil || string(b) != `{"exercise:math/exr:rank-of-sum":1}` {
		t.Errorf("JSON = %s, %v", b, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("stmt:math/thm:rank-nullity")
	f.Fuzz(func(t *testing.T, s string) {
		r, err := Parse(s)
		if err != nil {
			return
		}
		if again, err := Parse(r.String()); err != nil || again != r {
			t.Errorf("%q does not survive a second read", s)
		}
	})
}

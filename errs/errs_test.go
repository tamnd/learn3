package errs

import (
	"errors"
	"fmt"
	"io"
	"testing"
)

func TestKind(t *testing.T) {
	err := fmt.Errorf("post: create: %w", Field("body", "the text is empty"))
	if !errors.Is(err, ErrInvalid) {
		t.Error("a wrapped field error is not ErrInvalid")
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("an invalid error matches ErrNotFound")
	}
	if got := KindOf(err); got != Invalid {
		t.Errorf("KindOf = %v, want %v", got, Invalid)
	}
	if got := KindOf(io.EOF); got != Internal {
		t.Errorf("KindOf(io.EOF) = %v, want %v", got, Internal)
	}
	if w := Wrap(NotFound, io.EOF, "no such note"); !errors.Is(w, io.EOF) || !errors.Is(w, ErrNotFound) {
		t.Error("a wrapped error must match its cause and its kind")
	}
}

func TestIn(t *testing.T) {
	err := &Error{}
	if !errors.As(Field("name", "at most %d characters", 60), &err) {
		t.Fatal("this is not an Error")
	}
	if got := err.In(func(f string) string { return map[string]string{"at most %d characters": "tối đa %d ký tự"}[f] }); got != "tối đa 60 ký tự" {
		t.Error(got)
	}
	if got := err.In(func(string) string { return "" }); got != "at most 60 characters" {
		t.Error(got)
	}
}

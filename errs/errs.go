// Package errs has the small set of error kinds that all parts of learn3 use.
//
// A service returns one of these kinds, and the HTTP layer gives each kind its status. Any other error is an internal fault, and its text is not shown to the user.
package errs

import (
	"errors"
	"fmt"
	"time"
)

// Kind says what went wrong in general.
type Kind uint8

// The kinds of errors.
const (
	Internal Kind = iota // a fault in the program or its environment
	Invalid              // the input is wrong
	SignIn               // the action needs an account
	Denied               // the person may not do this
	NotFound             // the thing does not exist, or the person may not know that it exists
	Conflict             // the thing changed since the person read it, or a name is in use
	TooMany              // a limit of speed or count
	TooLarge             // the input is larger than the limit
	Off                  // the host switched this off
)

var names = [...]string{"internal", "invalid", "sign-in", "denied", "not-found", "conflict", "too-many", "too-large", "off"}

func (k Kind) String() string {
	if int(k) < len(names) {
		return names[k]
	}
	return "internal"
}

// Error is an error that a user may see.
type Error struct {
	Kind  Kind
	Field string // the input field, if one field is wrong
	Msg   string // a sentence for the user
	Err   error  // the cause, for the log only

	// Wait is the time after which the same action can work, for the kind TooMany. It is zero when nobody knows it.
	Wait time.Duration

	// Format and Args made Msg. A page uses them to say the same sentence in another language.
	Format string
	Args   []any
}

// In returns the message in another language. The function gets the format in English and returns the other one, or an empty string when it has none.
func (e *Error) In(translate func(format string) string) string {
	if f := translate(e.Format); e.Format != "" && f != "" {
		return fmt.Sprintf(f, e.Args...)
	}
	return e.Msg
}

func (e *Error) Error() string {
	s := e.Msg
	if s == "" {
		s = e.Kind.String()
	}
	if e.Field != "" {
		s = e.Field + ": " + s
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Is makes errors.Is(err, errs.ErrNotFound) true for each error of the same kind.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind && t.Msg == "" && t.Field == "" && t.Err == nil
}

// Values to compare with errors.Is.
var (
	ErrInvalid  = &Error{Kind: Invalid}
	ErrSignIn   = &Error{Kind: SignIn}
	ErrDenied   = &Error{Kind: Denied}
	ErrNotFound = &Error{Kind: NotFound}
	ErrConflict = &Error{Kind: Conflict}
	ErrTooMany  = &Error{Kind: TooMany}
	ErrTooLarge = &Error{Kind: TooLarge}
	ErrOff      = &Error{Kind: Off}
)

// New returns an error of a kind with a message for the user.
func New(k Kind, format string, args ...any) error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, args...), Format: format, Args: args}
}

// Field returns an Invalid error for one input field.
func Field(field, format string, args ...any) error {
	return &Error{Kind: Invalid, Field: field, Msg: fmt.Sprintf(format, args...), Format: format, Args: args}
}

// Later returns a TooMany error for an action that can work after some time.
func Later(wait time.Duration, format string, args ...any) error {
	return &Error{Kind: TooMany, Msg: fmt.Sprintf(format, args...), Format: format, Args: args, Wait: wait}
}

// Wrap adds a kind and a message to a cause. The cause is for the log.
func Wrap(k Kind, err error, format string, args ...any) error {
	return &Error{Kind: k, Msg: fmt.Sprintf(format, args...), Format: format, Args: args, Err: err}
}

// KindOf returns the kind of err. An error from another package is Internal.
func KindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	return Internal
}

// Package id makes the ids of learn3: 63-bit numbers in the order of time.
//
// An id has 41 bits of milliseconds since 2026-01-01 UTC, 10 bits for the node and 12 bits of sequence. As text it has 13 characters of Crockford base32 in lower case, and the order of the text is the order of the numbers.
//
// An id shows when a thing was made. It is not a secret.
package id

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	nodeBits = 10
	seqBits  = 12
	seqMax   = 1<<seqBits - 1
	textLen  = 13

	// MaxNode is the largest node number.
	MaxNode = 1<<nodeBits - 1

	alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()

// ID is the id of a row. The zero value means "none".
type ID int64

// ErrText is the error for text that is not an id.
var ErrText = errors.New("not an id")

// String returns the 13 characters of the id.
func (i ID) String() string {
	var b [textLen]byte
	n := uint64(i)
	for k := textLen - 1; k >= 0; k-- {
		b[k] = alphabet[n&31]
		n >>= 5
	}
	return string(b[:])
}

// Time returns the time when the id was made.
func (i ID) Time() time.Time {
	return time.UnixMilli(int64(i)>>(nodeBits+seqBits) + epoch).UTC()
}

// IsZero reports whether the id is "none".
func (i ID) IsZero() bool { return i == 0 }

// Parse reads the text form. It takes upper and lower case, and reads "o" as 0, and "i" and "l" as 1.
func Parse(s string) (ID, error) {
	if len(s) != textLen {
		return 0, fmt.Errorf("%w: %q", ErrText, s)
	}
	var n uint64
	for k := range len(s) {
		v := values[s[k]]
		if v == bad || (k == 0 && v > 7) {
			return 0, fmt.Errorf("%w: %q", ErrText, s)
		}
		n = n<<5 | uint64(v)
	}
	return ID(n), nil
}

// MarshalText makes an id a string in JSON, because a JavaScript number holds only 53 bits.
func (i ID) MarshalText() ([]byte, error) { return []byte(i.String()), nil }

// UnmarshalText reads the text form. An empty text is the zero id.
func (i *ID) UnmarshalText(b []byte) error {
	if len(b) == 0 {
		*i = 0
		return nil
	}
	v, err := Parse(string(b))
	if err != nil {
		return err
	}
	*i = v
	return nil
}

// At returns the smallest id of a moment. Use it to find rows by time.
func At(t time.Time) ID {
	ms := t.UnixMilli() - epoch
	if ms < 0 {
		return 0
	}
	return ID(ms << (nodeBits + seqBits))
}

// Source makes ids. Each process that writes to the same database needs its own node number.
type Source struct {
	node int64
	now  func() time.Time

	mu   sync.Mutex
	last int64 // milliseconds since the epoch
	seq  int64
}

// NewSource returns a source for a node from 0 to MaxNode. A nil clock means time.Now.
func NewSource(node int, now func() time.Time) (*Source, error) {
	if node < 0 || node > MaxNode {
		return nil, fmt.Errorf("id: the node %d is not between 0 and %d", node, MaxNode)
	}
	if now == nil {
		now = time.Now
	}
	return &Source{node: int64(node), now: now}, nil
}

// Next returns an id that is larger than all earlier ids of this source. This is also true when the clock goes back.
func (s *Source) Next() ID {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms := max(s.now().UnixMilli()-epoch, 1)
	if ms > s.last {
		s.last, s.seq = ms, 0
	} else if s.seq++; s.seq > seqMax {
		// The sequence of this millisecond is full, so borrow the next one.
		s.last, s.seq = s.last+1, 0
	}
	return ID(s.last<<(nodeBits+seqBits) | s.node<<seqBits | s.seq)
}

const bad = 0xff

var values = func() (t [256]byte) {
	for i := range t {
		t[i] = bad
	}
	for i := range len(alphabet) {
		c := alphabet[i]
		t[c] = byte(i)
		if c >= 'a' {
			t[c-'a'+'A'] = byte(i)
		}
	}
	t['o'], t['O'] = 0, 0
	t['i'], t['I'], t['l'], t['L'] = 1, 1, 1, 1
	return t
}()

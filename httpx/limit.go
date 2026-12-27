package httpx

import (
	"net/netip"

	"github.com/tamnd/learn3/pace"
)

// Limiter limits the speed of each person or address.
type Limiter = pace.Limiter

// addressKey puts the addresses of one IPv6 network together, because one home has billions of them.
func addressKey(a netip.Addr) string {
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

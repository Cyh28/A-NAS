package protocol

import (
	"sync"

	"golang.org/x/time/rate"
)

// ownerLimits gives each member a limiter of its own, so one member's
// requests past the burst are refused (429 rate_limited) without slowing the
// others.
type ownerLimits struct {
	rate   rate.Limit
	burst  int
	mu     sync.Mutex
	limits map[string]*rate.Limiter
}

func newOwnerLimits(r rate.Limit, burst int) *ownerLimits {
	return &ownerLimits{rate: r, burst: burst, limits: map[string]*rate.Limiter{}}
}

// allow reports whether owner may make one more request now.
func (l *ownerLimits) allow(owner string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	limiter, ok := l.limits[owner]
	if !ok {
		limiter = rate.NewLimiter(l.rate, l.burst)
		l.limits[owner] = limiter
	}
	return limiter.Allow()
}

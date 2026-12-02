package accounts

import (
	"context"
	"time"
)

// deviceTokenAttempts is the name refused e-ink screen tokens count under in
// the sign-in failures, as agent tokens do (agentTokenAttempts). The family
// service keeps the screens and decides whether a token belongs to one; the
// Product Service reports here how that went (ADR 0041).
const deviceTokenAttempts = "\x00device token"

// DeviceTokenWait is how long the client (WithClientOrigin) must still wait
// before it may present a device token, or zero.
func (s *Service) DeviceTokenWait(ctx context.Context) time.Duration {
	return s.signIns.wait(s.now(), originFrom(ctx).throttleClient(), deviceTokenAttempts)
}

// DeviceTokenRefused counts a device token the family service refused.
func (s *Service) DeviceTokenRefused(ctx context.Context) {
	s.signIns.failed(s.now(), originFrom(ctx).throttleClient(), deviceTokenAttempts)
}

// DeviceTokenAccepted forgets the client's refused device tokens.
func (s *Service) DeviceTokenAccepted(ctx context.Context) {
	s.signIns.succeeded(originFrom(ctx).throttleClient(), deviceTokenAttempts)
}

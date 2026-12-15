package api

import (
	"context"
	"net/http"

	"atscan/internal/httpx"
	"atscan/internal/store"
)

// Daily limits, enforced here on the server; the site only displays them.
// Admins skip them, and so does everyone with DISABLE_QUOTAS (self-hosting,
// development).
const (
	anonScansPerDay = 10 // without an account; then the visitor is asked to create one (free)
	scansPerDay     = 50 // per account
	aiPerDay        = 20 // per account with a verified email: each AI call costs money
	sharesPerDay    = 20 // new share links per account

	// Per network, whatever the number of accounts created from it.
	networkScansPerDay = 25
	networkAIPerDay    = 30
)

// Quota kinds, counted per subject and day (table usage_counters).
const (
	kindScan  = "scan"
	kindAI    = "ai"
	kindShare = "share"
)

// dailyLimits are the viewer's limits, as shown by the site.
func dailyLimits(u *store.User) map[string]int {
	if u == nil {
		return map[string]int{kindScan: anonScansPerDay, kindAI: 0, kindShare: 0}
	}
	return map[string]int{kindScan: scansPerDay, kindAI: aiPerDay, kindShare: sharesPerDay}
}

// subject is who a quota is counted against: the account, else a keyed
// hash of the client IP.
func (s *Server) subject(r *http.Request, u *store.User) string {
	if u == nil {
		return s.networkSubject(r)
	}
	return "u:" + u.ID
}

func (s *Server) networkSubject(r *http.Request) string {
	return httpx.IPSubject(s.cfg.IPHashKey, httpx.ClientIP(r, s.cfg.TrustedProxies))
}

// unlimited: no daily limit applies to this user.
func (s *Server) unlimited(u *store.User) bool {
	return s.cfg.QuotasDisabled || (u != nil && u.IsAdmin)
}

// takeQuota counts one use against a daily limit, unless the user is
// unlimited.
func (s *Server) takeQuota(ctx context.Context, u *store.User, subject, kind string, limit int) error {
	if s.unlimited(u) {
		return nil
	}
	_, err := s.store.TakeQuota(ctx, subject, kind, limit)
	return err
}

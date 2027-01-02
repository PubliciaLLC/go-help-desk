package server

// cleanupOnlyAllow is what a restricted session may still reach (S1). It is
// the screen that ends sessions, the anonymous reads the shell needs before
// anything else, the three verify routes that let the session prove the factor
// the account has now, and the guest routes, which never use the session.
// Nothing here changes a factor: enrolment and passkey registration stay closed
// to a restricted session.
//
// The owner's connected apps are not on it: a restricted session neither reads
// nor disconnects them (S1).
//
// It is a function returning a fresh slice, not a package variable, so no
// caller can widen it in place. Widening it changes TestCleanupOnlyAllow_IsPinned.
func cleanupOnlyAllow() []string {
	return []string{
		"GET /health",
		"GET /api/v1/site",
		"GET /api/v1/logo",
		"GET /api/v1/branding/*",
		"GET /api/v1/setup/status",
		"GET /api/v1/me",
		"POST /api/v1/me/sessions/end-unverified",
		"POST /api/v1/auth/local/logout",
		"POST /api/v1/auth/local/mfa/verify",
		"POST /api/v1/auth/local/passkey/start",
		"POST /api/v1/auth/local/passkey/finish",
		// The guest routes of the guest router, by exact path (routes.go,
		// guestRouter). They never read the session: the viewer comes from the
		// guest token, or from nothing. A guest route added later is refused
		// until it is listed here on purpose. The actor rate limit still counts
		// a signed-in browser's guest writes; see
		// TestGuestWrites_CountAgainstTheSignedInAccountsBudget. The guest
		// answers are pinned by TestGuestRoutes_AnswerTheSameWhateverTheSessionCookie.
		"POST /api/v1/guest/tickets",
		"GET /api/v1/guest/fields",
		"POST /api/v1/guest/resend",
		"GET /api/v1/guest/ticket",
		"POST /api/v1/guest/follow-up",
		"POST /api/v1/guest/replies",
		"POST /api/v1/guest/attachments",
		// A CC's own link (WP-10). The three CC routes are the guest's copy
		// routes; the delete is a prefix, because {ccId} is a path segment, and
		// the only route under it is the remove route (guestRouter).
		"GET /api/v1/guest/ccs",
		"POST /api/v1/guest/ccs",
		"DELETE /api/v1/guest/ccs/*",
	}
}

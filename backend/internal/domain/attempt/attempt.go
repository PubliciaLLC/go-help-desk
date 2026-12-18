// Package attempt is the outcome of one attempt counted against a budget. It is
// the domain's half of internal/ratelimit: the domain names what it reads, the limiter fills it.
package attempt

import "time"

// Taken is the outcome of an attempt.
type Taken struct {
	Allowed bool
	// Count is the attempt count in the window this attempt was counted in,
	// this one included. Zero when the limiter is off.
	Count int
	// Reached is true for the one attempt whose Count is exactly the limit: the
	// moment the key is first spent in its window. Never true when the limiter
	// is off, and never again in the same window.
	Reached bool
	// Window identifies the window the attempt was counted in, for Refund.
	Window time.Time
	// RetryAfter is the time until this key's window ends, which is when it may
	// try again. Zero when the limiter is off, never negative.
	RetryAfter time.Duration
}

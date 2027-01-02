package attempt_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/attempt"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// ratelimit.Taken is an alias, so the limiter fills the very type the domain reads.
func TestTaken_IsTheLimitersType(t *testing.T) {
	var got attempt.Taken = ratelimit.Taken{Allowed: true, Count: 2}
	if !got.Allowed || got.Count != 2 {
		t.Errorf("got %+v", got)
	}
}

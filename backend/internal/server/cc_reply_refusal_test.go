package server

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// MCP calls the same reply door, so a copy's signed-in reply can be refused over
// MCP too. The refusal must carry words (Refusal), as the other rate limits'
// do: an empty one reached the caller as an error with no text.
func TestCopyBudget_TheRefusalCarriesWordsForMCP(t *testing.T) {
	s := &Server{ccReplyLimiter: ratelimit.New(newCountingStore(), "cc-reply", ccReplyPerHour, time.Hour)}
	id := uuid.New()
	var err error
	for range ccReplyPerHour + 1 {
		err = s.chargeCopyReply(context.Background(), id)
	}
	var refusal interface{ Refusal() string }
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, "too many attempts; please wait and try again", refusal.Refusal())
}

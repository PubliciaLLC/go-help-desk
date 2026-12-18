package server

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// MCP calls the same reply door, so a requester's reply can be refused over MCP
// too. The refusal must carry words (Refusal), as the copy's does.
func TestRequesterReply_TheRefusalCarriesWordsForMCP(t *testing.T) {
	s := &Server{requesterReplyLimiter: ratelimit.New(newCountingStore(), "requester-reply", requesterReplyPerHour, time.Hour)}
	id := uuid.New()
	var err error
	for range requesterReplyPerHour + 1 {
		err = s.chargeRequesterReply(context.Background(), id)
	}
	var ob *OnBehalfError
	require.True(t, errors.As(err, &ob), "%v", err)
	require.Equal(t, http.StatusTooManyRequests, ob.Status)
	require.Equal(t, "rate_limited", ob.Code)
	require.Positive(t, ob.RetryAfter)
	require.Equal(t, "too many attempts; please wait and try again", ob.Refusal())
}

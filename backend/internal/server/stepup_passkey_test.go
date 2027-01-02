package server

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// C-02, helper level. These pin the two pure session steps (what the session
// looks like after an assertion, and after a registration); the handlers that
// call them are exercised end to end, with a software authenticator, in
// stepup_passkey_handler_test.go. A pass here says nothing about whether the
// handlers still call the helpers.

func TestProvedAt_PasskeyStepsHelperLevel(t *testing.T) {
	stale := time.Now().Add(-20 * time.Minute)
	prev := auth.SessionData{
		UserID: uuid.New(), Role: user.RoleStaff, ProvedAt: stale, PasskeyOwed: true, PasskeyHeld: true,
	}

	t.Run("registering a passkey carries the earlier proof", func(t *testing.T) {
		got := markPasskeyRegistrationSatisfiesMFA(prev, uuid.New())
		require.True(t, got.ProvedAt.Equal(stale), "a key added by a borrowed session is not a proof")
		require.True(t, got.MFAPassed)
	})

	t.Run("an assertion from a passkey the account already had is a proof", func(t *testing.T) {
		now := time.Now()
		got := passkeyLoginSession(prev, &authmw.Actor{UserID: prev.UserID, Role: user.RoleAdmin}, now, uuid.New())
		require.True(t, got.ProvedAt.Equal(now))
		require.True(t, got.MFAPassed)
		require.True(t, got.FactorVerified)
		require.False(t, got.PasskeyOwed)
		require.False(t, got.PasskeyHeld)
		require.Equal(t, prev.UserID, got.UserID)
		require.Equal(t, user.RoleAdmin, got.Role, "the account's role as the actor has it")
	})
}

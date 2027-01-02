package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// OwingEnrolment turns a session into the one a removed last factor leaves
// behind: nothing proved, a pending window, and the enrolment owed.
func TestOwingEnrolment(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	const window = 15 * time.Minute

	cases := []struct {
		name        string
		passkey     bool
		provedAt    time.Time
		wantUntil   time.Time
		wantPasskey bool
	}{
		{
			name:        "totp owed, proof fresh: window is now plus 15m",
			passkey:     false,
			provedAt:    now,
			wantUntil:   now.Add(window),
			wantPasskey: false,
		},
		{
			name:        "passkey owed, proof fresh: window is now plus 15m",
			passkey:     true,
			provedAt:    now,
			wantUntil:   now.Add(window),
			wantPasskey: true,
		},
		{
			name:        "proof older than the window: window ends with the proof",
			passkey:     false,
			provedAt:    now.Add(-10 * time.Minute),
			wantUntil:   now.Add(-10 * time.Minute).Add(window),
			wantPasskey: false,
		},
		{
			name:        "proof 3m ago: window ends with the proof",
			passkey:     true,
			provedAt:    now.Add(-3 * time.Minute),
			wantUntil:   now.Add(-3 * time.Minute).Add(window),
			wantPasskey: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sd := SessionData{
				UserID:             uuid.New(),
				Role:               "user",
				MFAPassed:          true,
				FactorVerified:     true,
				PasskeyHeld:        true,
				ProvedWith:         "totp:abc",
				MustChangePassword: true,
				PendingMFASecret:   "SECRET",
				PendingPasskey:     `{"challenge":"x"}`,
				ProvedAt:           tc.provedAt,
				Epoch:              7,
			}
			got := sd.OwingEnrolment(tc.passkey, now)

			require.False(t, got.MFAPassed)
			require.False(t, got.FactorVerified)
			require.False(t, got.PasskeyHeld)
			require.Equal(t, "none", got.ProvedWith)
			require.Equal(t, tc.wantPasskey, got.PasskeyOwed)
			require.Equal(t, tc.wantUntil, got.PendingUntil)
			require.False(t, got.PendingExpired(now))
			require.True(t, got.PendingExpired(tc.wantUntil.Add(time.Second)))

			require.Empty(t, got.PendingMFASecret)
			require.Empty(t, got.PendingPasskey)
			require.Equal(t, tc.provedAt, got.ProvedAt)
			require.True(t, got.MustChangePassword)
			require.Equal(t, sd.UserID, got.UserID)
			require.Equal(t, sd.Epoch, got.Epoch)
		})
	}
}

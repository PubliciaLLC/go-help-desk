package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// OwingPasskeyAfterCode turns a restricted session in a passkey-required role
// into the half-signed-in session a password-and-code sign-in in that role
// reaches: the code is the proved factor, MFA is not passed, and a first
// passkey is owed within the enrolment window, which never outlasts the proof.
func TestOwingPasskeyAfterCode(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	const window = 15 * time.Minute

	cases := []struct {
		name      string
		provedAt  time.Time
		passkey   bool
		wantUntil time.Time
	}{
		{
			name:      "proof fresh: window is now plus 15m",
			provedAt:  now,
			wantUntil: now.Add(window),
		},
		{
			name:      "proof 10m old: window ends with the proof",
			provedAt:  now.Add(-10 * time.Minute),
			wantUntil: now.Add(-10 * time.Minute).Add(window),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sd := SessionData{
				UserID:         uuid.New(),
				Role:           "staff",
				MFAPassed:      true,
				FactorVerified: true,
				PasskeyHeld:    true,
				ProvedWith:     "totp:fp",
				ProvedAt:       tc.provedAt,
				PendingPasskey: `{"challenge":"x"}`,
				PendingUntil:   now.Add(time.Hour),
				Epoch:          7,
			}
			got := sd.OwingPasskeyAfterCode(now)

			require.False(t, got.MFAPassed)
			require.True(t, got.FactorVerified)
			require.Equal(t, "totp:fp", got.ProvedWith)
			require.Equal(t, tc.provedAt, got.ProvedAt)
			require.True(t, got.PasskeyOwed)
			require.False(t, got.PasskeyHeld)
			require.Empty(t, got.PendingPasskey)
			require.Equal(t, tc.wantUntil, got.PendingUntil)
			require.False(t, got.PendingExpired(tc.wantUntil))
			require.True(t, got.PendingExpired(tc.wantUntil.Add(time.Second)))
			require.Equal(t, sd.UserID, got.UserID)
			require.Equal(t, sd.Epoch, got.Epoch)
			require.False(t, Restricted(got, AccountFactors{TOTP: true, TOTPFingerprint: "fp"}))
		})
	}
}

// A session that already holds a passkey is not owed one.
func TestOwingPasskeyAfterCode_PasskeyHeldIsCleared(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	sd := SessionData{UserID: uuid.New(), MFAPassed: true, FactorVerified: true, PasskeyHeld: true, ProvedAt: now}
	got := sd.OwingPasskeyAfterCode(now)
	require.False(t, got.PasskeyHeld)
	require.True(t, got.PasskeyOwed)
}

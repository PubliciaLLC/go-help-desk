package userstore_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
)

// A factor a session writes is written only while the account still has the
// session's security epoch, decided under the user row lock. The interleaving
// that matters: an administrator's MFA reset holds the row, the session's
// write queues behind it, the reset commits. The write then reads the row as
// the reset left it, finds its epoch gone, and writes nothing; otherwise the
// factor would be on the account the owner just recovered. Same rig as the
// first-factor race (first_factor_race_test.go): a real pool, deterministic.
func TestFactorWrite_QueuedBehindAnMFAResetWritesNothing(t *testing.T) {
	cases := []struct {
		name    string
		write   func(r *factorRig) error
		stale   error
		written func(r *factorRig) bool
	}{
		{"TOTP, first", func(r *factorRig) error {
			_, _, err := r.users.SetSessionMFA(context.Background(), r.userID, "LATESECRET", 0, 0, false, "", user.FactorChangeEnds{})
			return err
		}, user.ErrSessionStale, totpOn},
		{"TOTP, replacing", func(r *factorRig) error {
			_, _, err := r.users.SetSessionMFA(context.Background(), r.userID, "LATESECRET", 0, 0, true, "", user.FactorChangeEnds{})
			return err
		}, user.ErrSessionStale, totpOn},
		{"passkey, first", func(r *factorRig) error {
			_, err := r.keys.CreateFromSession(context.Background(), r.newPasskey(), 0, r.pre, true)
			return err
		}, webauthn.ErrSessionStale, func(r *factorRig) bool { return r.passkeyCount() > 0 }},
		{"passkey, later", func(r *factorRig) error {
			_, err := r.keys.CreateFromSession(context.Background(), r.newPasskey(), 0, r.pre, false)
			return err
		}, webauthn.ErrSessionStale, func(r *factorRig) bool { return r.passkeyCount() > 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newFactorRig(t)
			r.hold()
			_, err := r.holderQ.ClearFactors(context.Background(), r.userID)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() { done <- tc.write(r) }()
			r.waitQueued()
			require.NoError(t, r.holder.Commit())

			require.ErrorIs(t, <-done, tc.stale)
			require.False(t, tc.written(r), "the factor was written after the reset")
		})
	}
}

// The same writes from a session of the account's current epoch go in: the
// refusal above is the epoch, not the lock.
func TestFactorWrite_FromTheCurrentEpochIsWritten(t *testing.T) {
	r := newFactorRig(t)
	ctx := context.Background()
	r.hold()
	_, err := r.holderQ.ClearFactors(ctx, r.userID)
	require.NoError(t, err)
	require.NoError(t, r.holder.Commit())

	pw := insertSessionRow(t, r.db.SQL, r.userID, auth.SessionData{UserID: r.userID, Role: user.RoleStaff, MFAPassed: true, ProvedWith: "password"})
	adopted, _, err := r.users.SetSessionMFA(ctx, r.userID, "NOWSECRET", 0, 1, false, pw, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.True(t, adopted)
	proved := insertSessionRow(t, r.db.SQL, r.userID, auth.SessionData{UserID: r.userID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
		ProvedWith: "totp:" + auth.TOTPFingerprint("NOWSECRET")})
	adopted, _, err = r.users.SetSessionMFA(ctx, r.userID, "NEXTSECRET", 0, 1, true, proved, user.FactorChangeEnds{})
	require.NoError(t, err)
	require.True(t, adopted)
	require.True(t, totpOn(r))
	// A session that proved the secret the account now holds (the one proved
	// above was replaced by the write before it, so it is restricted now).
	nowProved := insertSessionRow(t, r.db.SQL, r.userID, auth.SessionData{UserID: r.userID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
		ProvedWith: "totp:" + auth.TOTPFingerprint("NEXTSECRET")})
	_, err = r.keys.CreateFromSession(ctx, r.newPasskey(), 1, nowProved, false)
	require.NoError(t, err)
	require.EqualValues(t, 1, r.passkeyCount())
}

func totpOn(r *factorRig) bool {
	r.t.Helper()
	u, err := r.users.GetByIDAdmin(context.Background(), r.userID)
	require.NoError(r.t, err)
	return u.MFAEnabled || u.MFASecret != ""
}

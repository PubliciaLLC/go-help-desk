package auth

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// ProvesFactor is the per-session half of the ending rule: a session counts
// as proving a factor only when it verified one the account still holds.
func TestProvesFactor(t *testing.T) {
	keyA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	keyB := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	const fp = "0123456789abcdef"
	const oldFP = "fedcba9876543210"

	withKeyA := AccountFactors{Passkeys: []uuid.UUID{keyA}}
	withTOTP := AccountFactors{TOTP: true, TOTPFingerprint: fp}
	withBoth := AccountFactors{TOTP: true, TOTPFingerprint: fp, Passkeys: []uuid.UUID{keyA}}
	none := AccountFactors{}

	verified := func(provedWith string) SessionData {
		return SessionData{FactorVerified: true, ProvedWith: provedWith}
	}

	cases := []struct {
		name string
		sd   SessionData
		a    AccountFactors
		want bool
	}{
		{"passkey present", verified("passkey:" + keyA.String()), withKeyA, true},
		{"passkey absent, another key held", verified("passkey:" + keyB.String()), withKeyA, false},
		{"passkey absent, no passkeys", verified("passkey:" + keyA.String()), withTOTP, false},
		{"passkey unparseable id", verified("passkey:not-a-uuid"), withKeyA, false},
		{"passkey empty id", verified("passkey:"), withKeyA, false},
		{"passkey present among both factors", verified("passkey:" + keyA.String()), withBoth, true},
		{"totp current", verified("totp:" + fp), withTOTP, true},
		{"totp current among both factors", verified("totp:" + fp), withBoth, true},
		{"totp old fingerprint", verified("totp:" + oldFP), withTOTP, false},
		{"totp on account with no totp", verified("totp:" + fp), withKeyA, false},
		{"totp on account with no factor", verified("totp:" + fp), none, false},
		{"empty proof", verified(""), withBoth, false},
		{"none", verified("none"), withBoth, false},
		{"password", verified("password"), withBoth, false},
		{"sso", verified("sso"), withBoth, false},
		{"unknown value", verified("whatever"), withBoth, false},
		{"valid proof, not verified", SessionData{FactorVerified: false, ProvedWith: "totp:" + fp}, withTOTP, false},
		{"valid passkey proof, not verified", SessionData{FactorVerified: false, ProvedWith: "passkey:" + keyA.String()}, withKeyA, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ProvesFactor(tc.sd, tc.a))
		})
	}
}

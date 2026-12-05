package auth

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Every row of the switch in Restricted, then the edges the switch leaves
// open: a malformed passkey id, an empty fingerprint, a nil Passkeys slice.
func TestRestricted(t *testing.T) {
	keyA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	keyB := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	const fp = "0123456789abcdef"
	const otherFP = "fedcba9876543210"

	// Every factor set below is read with the instance's MFA setting on. The
	// table runs each row again with it off, where nothing is restricted.
	withKeyA := AccountFactors{InstanceMFA: true, Passkeys: []uuid.UUID{keyA}}
	withTOTP := AccountFactors{InstanceMFA: true, TOTP: true, TOTPFingerprint: fp}
	withBoth := AccountFactors{InstanceMFA: true, TOTP: true, TOTPFingerprint: fp, Passkeys: []uuid.UUID{keyA}}
	none := AccountFactors{InstanceMFA: true}

	// proven builds a session that passed MFA and proved a factor with the
	// given ProvedWith. Only the fields Restricted reads are set.
	proven := func(provedWith string) SessionData {
		return SessionData{MFAPassed: true, FactorVerified: true, ProvedWith: provedWith}
	}

	cases := []struct {
		name string
		sd   SessionData
		a    AccountFactors
		want bool
	}{
		// Account with no factor: never restricted.
		{"no factor, password only", SessionData{MFAPassed: true, ProvedWith: "password"}, none, false},
		{"no factor, proved, passkey id", proven("passkey:" + keyA.String()), none, false},
		{"no factor, unknown value", proven("none"), none, false},

		// Not MFA passed: never restricted (a pending session is not a
		// signed-in one).
		{"pending, factor present, unproved", SessionData{FactorVerified: false, ProvedWith: "password"}, withBoth, false},
		{"pending, proved factor, not MFAPassed", SessionData{FactorVerified: true, ProvedWith: "totp:" + fp}, withTOTP, false},
		{"pending, passkey proof, not MFAPassed", SessionData{FactorVerified: true, ProvedWith: "passkey:" + keyB.String()}, withKeyA, false},

		// SSO sign-ins are never restricted, whatever the account holds.
		{"sso with factors", proven("sso"), withBoth, false},
		{"sso with no factor", proven("sso"), none, false},
		{"sso, factor not verified", SessionData{MFAPassed: true, ProvedWith: "sso"}, withBoth, false},

		// A session that proved no factor on a factor-holding account.
		{"password only, factor present", SessionData{MFAPassed: true, ProvedWith: "password"}, withBoth, true},
		{"not factor verified, totp present", SessionData{MFAPassed: true, ProvedWith: "totp:" + fp}, withTOTP, true},
		{"not factor verified, empty ProvedWith", SessionData{MFAPassed: true}, withBoth, true},

		// Legacy: saved before ProvedWith existed. Trusted at load.
		{"legacy empty ProvedWith", proven(""), withBoth, false},
		{"legacy empty ProvedWith, totp only", proven(""), withTOTP, false},

		// Passkey proofs.
		{"passkey still held", proven("passkey:" + keyA.String()), withKeyA, false},
		{"passkey still held among others", proven("passkey:" + keyA.String()), AccountFactors{InstanceMFA: true, Passkeys: []uuid.UUID{keyB, keyA}}, false},
		{"passkey removed", proven("passkey:" + keyB.String()), withKeyA, true},
		{"passkey removed, TOTP remains", proven("passkey:" + keyB.String()), withBoth, true},
		{"passkey, nil Passkeys", proven("passkey:" + keyA.String()), AccountFactors{InstanceMFA: true, TOTP: true, TOTPFingerprint: fp}, true},
		{"passkey, malformed id", proven("passkey:not-a-uuid"), withKeyA, true},
		{"passkey, empty id", proven("passkey:"), withKeyA, true},
		{"passkey, id differs in the last digit", proven("passkey:11111111-1111-1111-1111-111111111112"), withKeyA, true},

		// TOTP proofs: the fingerprint of the current secret must match.
		{"totp current", proven("totp:" + fp), withTOTP, false},
		{"totp current, passkey also held", proven("totp:" + fp), withBoth, false},
		{"totp, secret replaced", proven("totp:" + otherFP), withTOTP, true},
		{"totp, TOTP removed", proven("totp:" + fp), withKeyA, true},
		{"totp, TOTP off but fingerprint stale", proven("totp:" + fp), AccountFactors{InstanceMFA: true, TOTPFingerprint: fp, Passkeys: []uuid.UUID{keyA}}, true},
		{"totp, empty fingerprint", proven("totp:"), withTOTP, true},
		{"totp, empty fingerprint, account fingerprint empty too", proven("totp:"), AccountFactors{InstanceMFA: true, TOTP: true}, false},

		// Anything else is restricted: "none" is a withdrawn proof.
		{"none", proven("none"), withBoth, true},
		{"none, no factor", proven("none"), none, false},
		{"unknown value", proven("magic"), withBoth, true},
		{"prefix without colon", proven("passkey"), withKeyA, true},
		{"totp prefix without colon", proven("totp"), withTOTP, true},
		{"password is not a factor proof", proven("password"), withTOTP, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Restricted(tc.sd, tc.a); got != tc.want {
				t.Errorf("Restricted(%+v, %+v) = %v, want %v", tc.sd, tc.a, got, tc.want)
			}
		})
		// B2: with the instance setting off, a sign-in owes no second step, so
		// no session is restricted, whatever the account holds.
		t.Run(tc.name+", instance MFA off", func(t *testing.T) {
			off := tc.a
			off.InstanceMFA = false
			if got := Restricted(tc.sd, off); got {
				t.Errorf("Restricted(%+v, instance off, %+v) = true, want false", tc.sd, off)
			}
		})
	}
}

func TestAccountFactorsAny(t *testing.T) {
	cases := []struct {
		name string
		a    AccountFactors
		want bool
	}{
		{"nothing", AccountFactors{}, false},
		{"TOTP", AccountFactors{TOTP: true, TOTPFingerprint: "x"}, true},
		{"one passkey", AccountFactors{Passkeys: []uuid.UUID{uuid.New()}}, true},
		{"empty non-nil passkeys", AccountFactors{Passkeys: []uuid.UUID{}}, false},
		{"fingerprint alone is not a factor", AccountFactors{TOTPFingerprint: "x"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Any(); got != tc.want {
				t.Errorf("Any() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTOTPFingerprint(t *testing.T) {
	cases := []struct {
		name, secret, want string
	}{
		// sha256 of the empty string begins e3b0c44298fc1c14. The SQL side is
		// pinned against Postgres in totpfingerprint_db_test.go.
		{"empty secret still hashes", "", "e3b0c44298fc1c14"},
		{"typical secret is sixteen lower-case hex", "JBSWY3DPEHPK3PXP", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TOTPFingerprint(tc.secret)
			if len(got) != 16 {
				t.Fatalf("TOTPFingerprint(%q) = %q, want 16 characters", tc.secret, got)
			}
			for _, c := range got {
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
					t.Fatalf("TOTPFingerprint(%q) = %q, want lower-case hex", tc.secret, got)
				}
			}
			if tc.want != "" && got != tc.want {
				t.Errorf("TOTPFingerprint(%q) = %q, want %q", tc.secret, got, tc.want)
			}
		})
	}
}

// ProofLost is the staleness half of Restricted without the MFAPassed test: a
// session that has not finished its second step still loses its proof when the
// account replaces or removes the factor it verified.
func TestProofLost(t *testing.T) {
	keyA := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	keyB := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	const fp = "0123456789abcdef"
	const otherFP = "fedcba9876543210"

	withKeyA := AccountFactors{InstanceMFA: true, Passkeys: []uuid.UUID{keyA}}
	withTOTP := AccountFactors{InstanceMFA: true, TOTP: true, TOTPFingerprint: fp}
	none := AccountFactors{InstanceMFA: true}

	// verified builds a session that verified a factor and has not passed MFA:
	// the half-signed-in shape the load rule leaves unrestricted.
	verified := func(provedWith string) SessionData {
		return SessionData{FactorVerified: true, ProvedWith: provedWith}
	}

	cases := []struct {
		name string
		sd   SessionData
		a    AccountFactors
		want bool
	}{
		{"pending, totp still the account's", verified("totp:" + fp), withTOTP, false},
		{"pending, totp replaced", verified("totp:" + otherFP), withTOTP, true},
		{"pending, totp removed", verified("totp:" + fp), none, false},
		{"pending, totp removed while a passkey remains", verified("totp:" + fp), AccountFactors{InstanceMFA: true, Passkeys: []uuid.UUID{keyA}}, true},
		{"pending, passkey still held", verified("passkey:" + keyA.String()), withKeyA, false},
		{"pending, passkey gone", verified("passkey:" + keyB.String()), withKeyA, true},
		{"pending, passkey id malformed", verified("passkey:not-a-uuid"), withKeyA, true},
		{"pending, unknown proof", verified("none"), withTOTP, true},
		{"pending, legacy empty proof", verified(""), withTOTP, false},
		{"pending, sso", verified("sso"), withTOTP, false},
		{"pending, not factor verified", SessionData{ProvedWith: "totp:" + otherFP}, withTOTP, false},
		{"stale proof, account has no factor", verified("totp:" + fp), none, false},
		{"stale proof, instance MFA off", verified("totp:" + otherFP), AccountFactors{TOTP: true, TOTPFingerprint: fp}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ProofLost(tc.sd, tc.a))
		})
	}
}
